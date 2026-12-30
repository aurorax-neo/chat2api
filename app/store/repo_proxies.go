package store

import (
	"fmt"
	"strings"
	"time"
)

const proxySelectCols = `id, name, protocol, host, port, username, password, url, status, last_check_at, last_ok, latency_ms, exit_ip, exit_country, last_error, created_at, updated_at`

func scanProxy(scanner interface{ Scan(...any) error }) (*Proxy, error) {
	p := &Proxy{}
	var lastCheck, lastOK, created, updated int64
	if err := scanner.Scan(
		&p.ID, &p.Name, &p.Protocol, &p.Host, &p.Port, &p.Username, &p.Password, &p.URL,
		&p.Status, &lastCheck, &lastOK, &p.LatencyMS, &p.ExitIP, &p.ExitCountry, &p.LastError,
		&created, &updated,
	); err != nil {
		return nil, err
	}
	if lastCheck > 0 {
		t := fromUnix(lastCheck)
		p.LastCheckAt = &t
	}
	p.LastOK = lastOK != 0
	p.HasPassword = p.Password != ""
	p.URL = p.RedactedURL()
	p.CreatedAt = fromUnix(created)
	p.UpdatedAt = fromUnix(updated)
	return p, nil
}

func (s *Store) hydrateProxyCounts(proxies []*Proxy) {
	if len(proxies) == 0 {
		return
	}
	byID := make(map[int64]*Proxy, len(proxies))
	for _, p := range proxies {
		if p != nil {
			byID[p.ID] = p
		}
	}
	if rows, err := s.db.Query(`SELECT proxy_id, COUNT(*) FROM accounts WHERE proxy_id > 0 GROUP BY proxy_id`); err == nil {
		for rows.Next() {
			var pid, cnt int64
			if rows.Scan(&pid, &cnt) == nil {
				if pr, ok := byID[pid]; ok {
					pr.AccountCnt = cnt
				}
			}
		}
		_ = rows.Close()
	}
}

func (s *Store) ListProxiesPage(p PageParams) PageResult[*Proxy] {
	page, pageSize, offset := p.Normalize()
	var where []string
	var args []any
	if q := strings.TrimSpace(p.Search); q != "" {
		like := "%" + strings.ToLower(q) + "%"
		where = append(where, `(lower(name) LIKE ? OR lower(host) LIKE ? OR lower(username) LIKE ? OR lower(exit_ip) LIKE ?)`)
		args = append(args, like, like, like, like)
	}
	if st := strings.ToLower(strings.TrimSpace(p.Status)); st != "" {
		where = append(where, `status = ?`)
		args = append(args, st)
	}
	if proto := strings.ToLower(strings.TrimSpace(p.Platform)); proto != "" {
		where = append(where, `protocol = ?`)
		args = append(args, proto)
	}
	cond := ""
	if len(where) > 0 {
		cond = " WHERE " + strings.Join(where, " AND ")
	}
	var total int64
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM proxies`+cond, args...).Scan(&total)

	rows, err := s.db.Query(fmt.Sprintf(`SELECT %s FROM proxies%s ORDER BY id DESC LIMIT ? OFFSET ?`, proxySelectCols, cond), append(append([]any{}, args...), pageSize, offset)...)
	if err != nil {
		return NewPageResult([]*Proxy{}, total, page, pageSize)
	}
	items := make([]*Proxy, 0)
	for rows.Next() {
		if pr, err := scanProxy(rows); err == nil {
			items = append(items, pr)
		}
	}
	_ = rows.Close()
	s.hydrateProxyCounts(items)
	return NewPageResult(items, total, page, pageSize)
}

func (s *Store) ListAllProxies() []*Proxy {
	rows, err := s.db.Query(`SELECT ` + proxySelectCols + ` FROM proxies ORDER BY id ASC`)
	if err != nil {
		return []*Proxy{}
	}
	items := make([]*Proxy, 0)
	for rows.Next() {
		if pr, err := scanProxy(rows); err == nil {
			items = append(items, pr)
		}
	}
	_ = rows.Close()
	s.hydrateProxyCounts(items)
	return items
}

func (s *Store) ListProxies() []*Proxy { return s.ListAllProxies() }

func (s *Store) GetProxy(id int64) *Proxy {
	row := s.db.QueryRow(`SELECT `+proxySelectCols+` FROM proxies WHERE id = ?`, id)
	p, err := scanProxy(row)
	if err != nil {
		return nil
	}
	s.hydrateProxyCounts([]*Proxy{p})
	return p
}

// ProxyURL 返回活跃代理的完整连接 URL（停用或不存在返回空串）。
func (s *Store) ProxyURL(id int64) string {
	if id <= 0 {
		return ""
	}
	p := s.GetProxy(id)
	if p == nil || p.Status != StatusActive {
		return ""
	}
	return p.BuildURL()
}

// ResolveAccountProxyURL 解析账号的有效出站代理（Fail-Closed：若账号显式绑定了 ProxyID > 0 但该代理已停用或不存在，返回明确错误，绝不退回源站直连）。
func (s *Store) ResolveAccountProxyURL(acc *Account, fallbackGlobal string) (string, error) {
	if acc == nil || acc.ProxyID <= 0 {
		return strings.TrimSpace(fallbackGlobal), nil
	}
	if s == nil {
		return "", fmt.Errorf("bound proxy #%d cannot be verified (store unavailable)", acc.ProxyID)
	}
	p := s.GetProxy(acc.ProxyID)
	if p == nil {
		return "", fmt.Errorf("bound proxy #%d does not exist", acc.ProxyID)
	}
	if p.Status != StatusActive {
		return "", fmt.Errorf("bound proxy %q (#%d) is disabled", p.Name, acc.ProxyID)
	}
	return p.BuildURL(), nil
}

func normalizeProxyInput(in ProxyInput) (ProxyInput, error) {
	if strings.TrimSpace(in.Host) == "" && strings.TrimSpace(in.URL) != "" {
		parsed, err := ParseProxyURL(in.URL)
		if err != nil {
			return ProxyInput{}, err
		}
		if strings.TrimSpace(in.Name) != "" {
			parsed.Name = strings.TrimSpace(in.Name)
		}
		if strings.TrimSpace(in.Status) != "" {
			parsed.Status = in.Status
		}
		in = parsed
	}
	in.Host = strings.TrimSpace(in.Host)
	if in.Host == "" {
		return ProxyInput{}, fmt.Errorf("%w: proxy host is required", ErrInvalidInput)
	}
	if in.Port <= 0 || in.Port > 65535 {
		return ProxyInput{}, fmt.Errorf("%w: valid proxy port (1-65535) is required", ErrInvalidInput)
	}
	proto := strings.ToLower(strings.TrimSpace(in.Protocol))
	if proto == "" {
		proto = "http"
	}
	switch proto {
	case "http", "https", "socks5", "socks5h":
	default:
		return ProxyInput{}, fmt.Errorf("%w: unsupported proxy protocol %q", ErrInvalidInput, proto)
	}
	in.Protocol = proto
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" {
		in.Name = fmt.Sprintf("%s:%d", in.Host, in.Port)
	}
	st := normalizeStatus(in.Status, StatusActive)
	if st == StatusDisabled {
		st = StatusInactive
	}
	in.Status = st
	return in, nil
}

func (s *Store) CreateProxy(in ProxyInput) (*Proxy, error) {
	in, err := normalizeProxyInput(in)
	if err != nil {
		return nil, err
	}
	tmp := &Proxy{Protocol: in.Protocol, Host: in.Host, Port: in.Port, Username: in.Username, Password: in.Password}
	fullURL := tmp.BuildURL()
	now := time.Now().Unix()
	res, err := s.db.Exec(
		`INSERT INTO proxies(name, protocol, host, port, username, password, url, status, created_at, updated_at) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		in.Name, in.Protocol, in.Host, in.Port, in.Username, in.Password, fullURL, in.Status, now, now,
	)
	if err != nil {
		return nil, err
	}
	id, _ := res.LastInsertId()
	return s.GetProxy(id), nil
}

func (s *Store) BatchCreateProxies(urls []string) ([]*Proxy, []string) {
	created := make([]*Proxy, 0, len(urls))
	errs := make([]string, 0)
	for _, line := range urls {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		in, err := ParseProxyURL(line)
		if err != nil {
			errs = append(errs, fmt.Sprintf("%s: %v", line, err))
			continue
		}
		p, err := s.CreateProxy(in)
		if err != nil {
			errs = append(errs, fmt.Sprintf("%s: %v", line, err))
			continue
		}
		created = append(created, p)
	}
	return created, errs
}

func (s *Store) UpdateProxy(id int64, upd ProxyUpdate) (*Proxy, error) {
	p := s.GetProxy(id)
	if p == nil {
		return nil, fmt.Errorf("%w: proxy %d", ErrNotFound, id)
	}
	if upd.URL != nil && strings.TrimSpace(*upd.URL) != "" && upd.Host == nil {
		parsed, err := ParseProxyURL(*upd.URL)
		if err != nil {
			return nil, err
		}
		p.Protocol, p.Host, p.Port, p.Username = parsed.Protocol, parsed.Host, parsed.Port, parsed.Username
		if parsed.Password != "" && parsed.Password != "******" {
			p.Password = parsed.Password
		}
	}
	if upd.Name != nil && strings.TrimSpace(*upd.Name) != "" {
		p.Name = strings.TrimSpace(*upd.Name)
	}
	if upd.Protocol != nil && strings.TrimSpace(*upd.Protocol) != "" {
		proto := strings.ToLower(strings.TrimSpace(*upd.Protocol))
		switch proto {
		case "http", "https", "socks5", "socks5h":
			p.Protocol = proto
		default:
			return nil, fmt.Errorf("%w: unsupported proxy protocol %q", ErrInvalidInput, proto)
		}
	}
	if upd.Host != nil && strings.TrimSpace(*upd.Host) != "" {
		p.Host = strings.TrimSpace(*upd.Host)
	}
	if upd.Port != nil {
		if *upd.Port <= 0 || *upd.Port > 65535 {
			return nil, fmt.Errorf("%w: invalid port", ErrInvalidInput)
		}
		p.Port = *upd.Port
	}
	if upd.Username != nil {
		p.Username = *upd.Username
	}
	if upd.ClearPassword != nil && *upd.ClearPassword {
		p.Password = ""
	} else if upd.Password != nil && *upd.Password != "" {
		p.Password = *upd.Password
	}
	if upd.Status != nil {
		st := normalizeStatus(*upd.Status, p.Status)
		if st == StatusDisabled {
			st = StatusInactive
		}
		p.Status = st
	}
	fullURL := p.BuildURL()
	if _, err := s.db.Exec(
		`UPDATE proxies SET name=?, protocol=?, host=?, port=?, username=?, password=?, url=?, status=?, updated_at=? WHERE id=?`,
		p.Name, p.Protocol, p.Host, p.Port, p.Username, p.Password, fullURL, p.Status, time.Now().Unix(), id,
	); err != nil {
		return nil, err
	}
	go s.notifySync()
	return s.GetProxy(id), nil
}

func (s *Store) DeleteProxy(id int64) error {
	if s.GetProxy(id) == nil {
		return fmt.Errorf("%w: proxy %d", ErrNotFound, id)
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	_, _ = tx.Exec(`UPDATE accounts SET proxy_id = 0, updated_at = ? WHERE proxy_id = ?`, time.Now().Unix(), id)
	if _, err := tx.Exec(`DELETE FROM proxies WHERE id = ?`, id); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	go s.notifySync()
	return nil
}

func (s *Store) BatchDeleteProxies(ids []int64) (int64, error) {
	ids = dedupeIDs(ids)
	if len(ids) == 0 {
		return 0, nil
	}
	var deleted int64
	for _, id := range ids {
		if err := s.DeleteProxy(id); err == nil {
			deleted++
		}
	}
	return deleted, nil
}

func (s *Store) RecordProxyTest(id int64, res ProxyCheckResult) *Proxy {
	okInt := 0
	if res.OK {
		okInt = 1
	}
	now := time.Now().Unix()
	_, _ = s.db.Exec(
		`UPDATE proxies SET last_check_at=?, last_ok=?, latency_ms=?, exit_ip=?, exit_country=?, last_error=?, updated_at=? WHERE id=?`,
		now, okInt, res.LatencyMS, res.ExitIP, res.ExitCountry, res.Error, now, id,
	)
	return s.GetProxy(id)
}
