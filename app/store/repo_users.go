package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"golang.org/x/crypto/bcrypt"
)

func scanUser(scanner interface{ Scan(...any) error }) (*User, error) {
	u := &User{}
	var allowedJSON string
	var created, updated int64
	if err := scanner.Scan(
		&u.ID, &u.Email, &u.Username, &u.PasswordHash, &u.Role, &u.Status,
		&u.Balance, &u.BalanceTokens, &u.UsedTokens, &u.Concurrency,
		&allowedJSON, &u.TokenVersion, &u.Notes, &created, &updated,
	); err != nil {
		return nil, err
	}
	u.AllowedGroups = []int64{}
	if allowedJSON != "" && allowedJSON != "null" {
		_ = json.Unmarshal([]byte(allowedJSON), &u.AllowedGroups)
	}
	if u.AllowedGroups == nil {
		u.AllowedGroups = []int64{}
	}
	u.CreatedAt = fromUnix(created)
	u.UpdatedAt = fromUnix(updated)
	return u, nil
}

const userSelectCols = `id, email, username, password_hash, role, status, balance, balance_tokens, used_tokens, concurrency, allowed_groups, token_version, notes, created_at, updated_at`

func (s *Store) ListUsersPage(p PageParams) PageResult[*User] {
	page, pageSize, offset := p.Normalize()
	var where []string
	var args []any
	if q := strings.TrimSpace(p.Search); q != "" {
		like := "%" + strings.ToLower(q) + "%"
		where = append(where, `(lower(email) LIKE ? OR lower(username) LIKE ? OR lower(notes) LIKE ?)`)
		args = append(args, like, like, like)
	}
	if st := strings.ToLower(strings.TrimSpace(p.Status)); st != "" {
		where = append(where, `status = ?`)
		args = append(args, st)
	}
	if role := strings.ToLower(strings.TrimSpace(p.Role)); role != "" {
		where = append(where, `role = ?`)
		args = append(args, role)
	}
	cond := ""
	if len(where) > 0 {
		cond = " WHERE " + strings.Join(where, " AND ")
	}

	var total int64
	_ = s.db.QueryRow(`SELECT COUNT(*) FROM users`+cond, args...).Scan(&total)

	orderCol := "id"
	switch p.SortBy {
	case "email", "username", "balance", "used_tokens", "created_at":
		orderCol = p.SortBy
	}
	dir := "DESC"
	if strings.EqualFold(p.SortOrder, "asc") {
		dir = "ASC"
	}

	query := fmt.Sprintf(`SELECT %s FROM users%s ORDER BY %s %s LIMIT ? OFFSET ?`, userSelectCols, cond, orderCol, dir)
	qArgs := append(append([]any{}, args...), pageSize, offset)
	rows, err := s.db.Query(query, qArgs...)
	if err != nil {
		return NewPageResult([]*User{}, total, page, pageSize)
	}
	defer rows.Close()
	items := make([]*User, 0)
	for rows.Next() {
		if u, err := scanUser(rows); err == nil {
			items = append(items, u)
		}
	}
	return NewPageResult(items, total, page, pageSize)
}

func (s *Store) ListUsers() []*User {
	res := s.ListUsersPage(PageParams{Page: 1, PageSize: 1000, SortBy: "id", SortOrder: "asc"})
	return res.Items
}

func (s *Store) GetUser(id int64) *User {
	row := s.db.QueryRow(`SELECT `+userSelectCols+` FROM users WHERE id = ?`, id)
	u, err := scanUser(row)
	if err != nil {
		return nil
	}
	return u
}

func (s *Store) FindUserByEmail(email string) *User {
	email = strings.ToLower(strings.TrimSpace(email))
	if email == "" {
		return nil
	}
	row := s.db.QueryRow(`SELECT `+userSelectCols+` FROM users WHERE lower(email) = ?`, email)
	u, err := scanUser(row)
	if err != nil {
		return nil
	}
	return u
}

func (s *Store) FindUserByUsername(username string) *User {
	username = strings.ToLower(strings.TrimSpace(username))
	if username == "" {
		return nil
	}
	row := s.db.QueryRow(`SELECT `+userSelectCols+` FROM users WHERE lower(username) = ? OR lower(email) = ?`, username, username)
	u, err := scanUser(row)
	if err != nil {
		return nil
	}
	return u
}

func (s *Store) CreateUser(in UserInput) (*User, error) {
	email := strings.ToLower(strings.TrimSpace(in.Email))
	if email == "" || !strings.Contains(email, "@") {
		return nil, fmt.Errorf("%w: valid email is required", ErrInvalidInput)
	}
	if len(in.Password) < 6 {
		return nil, fmt.Errorf("%w: password must be at least 6 characters", ErrInvalidInput)
	}
	if s.FindUserByEmail(email) != nil {
		return nil, fmt.Errorf("%w: email already exists", ErrConflict)
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(in.Password), bcrypt.DefaultCost)
	if err != nil {
		return nil, err
	}
	username := strings.TrimSpace(in.Username)
	if username == "" {
		username = emailPrefix(email)
	}
	role := strings.ToLower(strings.TrimSpace(in.Role))
	if role != RoleAdmin {
		role = RoleUser
	}
	status := normalizeStatus(in.Status, StatusActive)
	if status != StatusActive && status != StatusDisabled {
		status = StatusActive
	}
	concurrency := s.GetSystemSettings().DefaultConcurrency
	if in.Concurrency != nil && *in.Concurrency >= 0 {
		concurrency = *in.Concurrency
	}
	allowed := dedupeIDs(in.AllowedGroups)
	now := time.Now().Unix()

	res, err := s.db.Exec(
		`INSERT INTO users(email, username, password_hash, role, status, balance, concurrency, allowed_groups, token_version, notes, created_at, updated_at)
		 VALUES(?, ?, ?, ?, ?, ?, ?, ?, 1, ?, ?, ?)`,
		email, username, string(hash), role, status, in.Balance, concurrency, mustJSON(allowed), strings.TrimSpace(in.Notes), now, now,
	)
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "unique") {
			return nil, fmt.Errorf("%w: email already exists", ErrConflict)
		}
		return nil, err
	}
	id, _ := res.LastInsertId()
	return s.GetUser(id), nil
}

func (s *Store) UpdateUser(id int64, upd UserUpdate) (*User, error) {
	u := s.GetUser(id)
	if u == nil {
		return nil, fmt.Errorf("%w: user %d", ErrNotFound, id)
	}
	revokeTokens := false
	if upd.Email != nil {
		email := strings.ToLower(strings.TrimSpace(*upd.Email))
		if email == "" || !strings.Contains(email, "@") {
			return nil, fmt.Errorf("%w: invalid email", ErrInvalidInput)
		}
		if other := s.FindUserByEmail(email); other != nil && other.ID != id {
			return nil, fmt.Errorf("%w: email already exists", ErrConflict)
		}
		u.Email = email
	}
	if upd.Username != nil && strings.TrimSpace(*upd.Username) != "" {
		u.Username = strings.TrimSpace(*upd.Username)
	}
	if upd.Password != nil && *upd.Password != "" {
		if len(*upd.Password) < 6 {
			return nil, fmt.Errorf("%w: password must be at least 6 characters", ErrInvalidInput)
		}
		hash, err := bcrypt.GenerateFromPassword([]byte(*upd.Password), bcrypt.DefaultCost)
		if err != nil {
			return nil, err
		}
		u.PasswordHash = string(hash)
		u.TokenVersion++
		revokeTokens = true
	}
	origRole := u.Role
	origStatus := u.Status
	if upd.Role != nil {
		role := strings.ToLower(strings.TrimSpace(*upd.Role))
		if role == RoleAdmin || role == RoleUser {
			u.Role = role
		}
	}
	if upd.Status != nil {
		st := normalizeStatus(*upd.Status, u.Status)
		if st == StatusInactive {
			st = StatusDisabled
		}
		if st != u.Status && st == StatusDisabled {
			u.TokenVersion++
			revokeTokens = true
		}
		u.Status = st
	}
	if origRole == RoleAdmin && origStatus == StatusActive && (u.Role != RoleAdmin || u.Status != StatusActive) {
		var activeAdmins int64
		_ = s.db.QueryRow(`SELECT COUNT(*) FROM users WHERE role = ? AND status = ?`, RoleAdmin, StatusActive).Scan(&activeAdmins)
		if activeAdmins <= 1 {
			return nil, fmt.Errorf("%w: cannot disable or demote the last active admin user", ErrConflict)
		}
	}
	if upd.Balance != nil {
		u.Balance = *upd.Balance
	}
	if upd.Concurrency != nil && *upd.Concurrency >= 0 {
		u.Concurrency = *upd.Concurrency
	}
	if upd.AllowedGroups != nil {
		u.AllowedGroups = dedupeIDs(*upd.AllowedGroups)
	}
	if upd.Notes != nil {
		u.Notes = strings.TrimSpace(*upd.Notes)
	}
	now := time.Now().Unix()
	if _, err := s.db.Exec(
		`UPDATE users SET email=?, username=?, password_hash=?, role=?, status=?, balance=?, concurrency=?, allowed_groups=?, token_version=?, notes=?, updated_at=? WHERE id=?`,
		u.Email, u.Username, u.PasswordHash, u.Role, u.Status, u.Balance, u.Concurrency, mustJSON(u.AllowedGroups), u.TokenVersion, u.Notes, now, id,
	); err != nil {
		return nil, err
	}
	if revokeTokens {
		s.RevokeUserRefreshTokens(id)
	}
	return s.GetUser(id), nil
}

// AdjustUserBalance 调整用户余额：mode="add" | "subtract" | "set"。
func (s *Store) AdjustUserBalance(id int64, amount float64, mode string) (*User, error) {
	u := s.GetUser(id)
	if u == nil {
		return nil, fmt.Errorf("%w: user %d", ErrNotFound, id)
	}
	next := u.Balance
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "set":
		next = amount
	case "subtract", "deduct":
		next -= amount
	default:
		next += amount
	}
	if next < 0 {
		next = 0
	}
	if _, err := s.db.Exec(`UPDATE users SET balance = ?, updated_at = ? WHERE id = ?`, next, time.Now().Unix(), id); err != nil {
		return nil, err
	}
	return s.GetUser(id), nil
}

func (s *Store) IncrementTokenVersion(id int64) error {
	_, err := s.db.Exec(`UPDATE users SET token_version = token_version + 1, updated_at = ? WHERE id = ?`, time.Now().Unix(), id)
	s.RevokeUserRefreshTokens(id)
	return err
}

func (s *Store) BatchDisableUsers(ids []int64) (int64, error) {
	ids = dedupeIDs(ids)
	if len(ids) == 0 {
		return 0, nil
	}
	now := time.Now().Unix()
	var affected int64
	for _, id := range ids {
		res, err := s.db.Exec(`UPDATE users SET status = ?, token_version = token_version + 1, updated_at = ? WHERE id = ? AND role != ?`, StatusDisabled, now, id, RoleAdmin)
		if err != nil {
			return affected, err
		}
		n, _ := res.RowsAffected()
		affected += n
		if n > 0 {
			s.RevokeUserRefreshTokens(id)
		}
	}
	return affected, nil
}

func (s *Store) DeleteUser(id int64) error {
	u := s.GetUser(id)
	if u == nil {
		return fmt.Errorf("%w: user %d", ErrNotFound, id)
	}
	if u.Role == RoleAdmin {
		var admins int64
		_ = s.db.QueryRow(`SELECT COUNT(*) FROM users WHERE role = ?`, RoleAdmin).Scan(&admins)
		if admins <= 1 {
			return fmt.Errorf("%w: cannot delete the last admin user", ErrConflict)
		}
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	_, _ = tx.Exec(`DELETE FROM refresh_tokens WHERE user_id = ?`, id)
	_, _ = tx.Exec(`DELETE FROM api_keys WHERE user_id = ?`, id)
	_, _ = tx.Exec(`DELETE FROM subscriptions WHERE user_id = ?`, id)
	if _, err := tx.Exec(`DELETE FROM users WHERE id = ?`, id); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) AuthenticateEmail(email, password string) (*User, error) {
	u := s.FindUserByEmail(email)
	if u == nil {
		return nil, fmt.Errorf("invalid email or password")
	}
	if u.Status != StatusActive {
		return nil, fmt.Errorf("user account is disabled")
	}
	if err := bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(password)); err != nil {
		return nil, fmt.Errorf("invalid email or password")
	}
	return u, nil
}

func (s *Store) ChangeOwnPassword(userID int64, oldPassword, newPassword string) error {
	if len(newPassword) < 6 {
		return fmt.Errorf("%w: password must be at least 6 characters", ErrInvalidInput)
	}
	u := s.GetUser(userID)
	if u == nil {
		return fmt.Errorf("%w: user %d", ErrNotFound, userID)
	}
	if bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(oldPassword)) != nil {
		return fmt.Errorf("%w: old password is incorrect", ErrInvalidInput)
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(newPassword), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	if _, err := s.db.Exec(`UPDATE users SET password_hash = ?, token_version = token_version + 1, updated_at = ? WHERE id = ?`, string(hash), time.Now().Unix(), userID); err != nil {
		return err
	}
	s.RevokeUserRefreshTokens(userID)
	return nil
}

func (s *Store) ResetPasswordByEmail(email, newPassword string) error {
	if len(newPassword) < 6 {
		return fmt.Errorf("%w: password must be at least 6 characters", ErrInvalidInput)
	}
	u := s.FindUserByEmail(email)
	if u == nil {
		return fmt.Errorf("%w: user not found", ErrNotFound)
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(newPassword), bcrypt.DefaultCost)
	if err != nil {
		return err
	}
	if _, err := s.db.Exec(`UPDATE users SET password_hash = ?, token_version = token_version + 1, updated_at = ? WHERE id = ?`, string(hash), time.Now().Unix(), u.ID); err != nil {
		return err
	}
	s.RevokeUserRefreshTokens(u.ID)
	return nil
}

// ─── Refresh Tokens & Verify Codes ───────────────────────────────────────────

func (s *Store) SaveRefreshToken(tokenHash string, userID int64, familyID string, exp time.Time) error {
	now := time.Now().Unix()
	_, _ = s.db.Exec(`DELETE FROM refresh_tokens WHERE expires_at < ?`, now-86400)
	_, err := s.db.Exec(
		`INSERT INTO refresh_tokens(token_hash, user_id, family_id, expires_at, revoked_at, created_at) VALUES(?, ?, ?, ?, 0, ?)`,
		tokenHash, userID, familyID, exp.Unix(), now,
	)
	return err
}

// ConsumeRefreshToken 校验并单次消耗 refresh token；若检测到重放已撤销 token，则撤销同 family 全部 token。
func (s *Store) ConsumeRefreshToken(tokenHash string) (*RefreshToken, error) {
	rt := &RefreshToken{}
	var exp, revoked, created int64
	err := s.db.QueryRow(
		`SELECT id, token_hash, user_id, family_id, expires_at, revoked_at, created_at FROM refresh_tokens WHERE token_hash = ?`,
		tokenHash,
	).Scan(&rt.ID, &rt.TokenHash, &rt.UserID, &rt.FamilyID, &exp, &revoked, &created)
	if err == sql.ErrNoRows {
		return nil, fmt.Errorf("%w: invalid refresh token", ErrNotFound)
	}
	if err != nil {
		return nil, err
	}
	now := time.Now().Unix()
	if revoked > 0 {
		// 检测到已轮换/已撤销 token 重放，撤销整个家族防止盗用扩散。
		_, _ = s.db.Exec(`UPDATE refresh_tokens SET revoked_at = ? WHERE family_id = ? AND revoked_at = 0`, now, rt.FamilyID)
		return nil, fmt.Errorf("refresh token already used or revoked")
	}
	if exp <= now {
		return nil, fmt.Errorf("refresh token expired")
	}
	res, err := s.db.Exec(`UPDATE refresh_tokens SET revoked_at = ? WHERE id = ? AND revoked_at = 0`, now, rt.ID)
	if err != nil {
		return nil, err
	}
	n, _ := res.RowsAffected()
	if n != 1 {
		_, _ = s.db.Exec(`UPDATE refresh_tokens SET revoked_at = ? WHERE family_id = ? AND revoked_at = 0`, now, rt.FamilyID)
		return nil, fmt.Errorf("refresh token already consumed")
	}
	rt.ExpiresAt = fromUnix(exp)
	rt.RevokedAt = fromUnix(now)
	rt.CreatedAt = fromUnix(created)
	return rt, nil
}

func (s *Store) RevokeRefreshToken(tokenHash string) {
	_, _ = s.db.Exec(`UPDATE refresh_tokens SET revoked_at = ? WHERE token_hash = ? AND revoked_at = 0`, time.Now().Unix(), tokenHash)
}

func (s *Store) RevokeUserRefreshTokens(userID int64) {
	_, _ = s.db.Exec(`UPDATE refresh_tokens SET revoked_at = ? WHERE user_id = ? AND revoked_at = 0`, time.Now().Unix(), userID)
}

func (s *Store) SaveVerifyCode(email, purpose, codeHash string, exp time.Time) error {
	email = strings.ToLower(strings.TrimSpace(email))
	now := time.Now().Unix()
	_, _ = s.db.Exec(`DELETE FROM verify_codes WHERE expires_at < ?`, now-3600)
	_, err := s.db.Exec(
		`INSERT INTO verify_codes(email, purpose, code_hash, expires_at, used_at, created_at) VALUES(?, ?, ?, ?, 0, ?)`,
		email, strings.TrimSpace(purpose), codeHash, exp.Unix(), now,
	)
	return err
}

func (s *Store) LastVerifyCodeTime(email, purpose string) time.Time {
	email = strings.ToLower(strings.TrimSpace(email))
	var ts int64
	if err := s.db.QueryRow(
		`SELECT created_at FROM verify_codes WHERE lower(email) = ? AND purpose = ? ORDER BY created_at DESC LIMIT 1`,
		email, strings.TrimSpace(purpose),
	).Scan(&ts); err != nil {
		return time.Time{}
	}
	return fromUnix(ts)
}

func (s *Store) ConsumeVerifyCode(email, purpose, codeHash string) bool {
	email = strings.ToLower(strings.TrimSpace(email))
	now := time.Now().Unix()
	var id int64
	err := s.db.QueryRow(
		`SELECT id FROM verify_codes WHERE lower(email) = ? AND purpose = ? AND code_hash = ? AND used_at = 0 AND expires_at > ? ORDER BY id DESC LIMIT 1`,
		email, strings.TrimSpace(purpose), codeHash, now,
	).Scan(&id)
	if err != nil {
		return false
	}
	res, err := s.db.Exec(`UPDATE verify_codes SET used_at = ? WHERE id = ? AND used_at = 0`, now, id)
	if err != nil {
		return false
	}
	n, _ := res.RowsAffected()
	return n == 1
}
