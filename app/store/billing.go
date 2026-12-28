package store

import (
	"database/sql"
	"fmt"
	"sort"
	"strings"
	"time"
)

// ─── 计费模型：套餐 / 订阅 / 订单 / 兑换码 ──────────────────────────────────

type Plan struct {
	ID           int64     `json:"id"`
	Name         string    `json:"name"`
	Description  string    `json:"description,omitempty"`
	PriceCents   int64     `json:"price_cents"`
	TokenQuota   int64     `json:"token_quota"`
	DurationDays int       `json:"duration_days"`
	Status       string    `json:"status"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

type Subscription struct {
	ID         int64     `json:"id"`
	UserID     int64     `json:"user_id"`
	PlanID     int64     `json:"plan_id"`
	Status     string    `json:"status"`
	TokenQuota int64     `json:"token_quota"`
	UsedTokens int64     `json:"used_tokens"`
	StartAt    int64     `json:"start_at"`
	EndAt      int64     `json:"end_at"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}

type Order struct {
	ID            int64     `json:"id"`
	OrderNo       string    `json:"order_no"`
	UserID        int64     `json:"user_id"`
	PlanID        int64     `json:"plan_id"`
	AmountCents   int64     `json:"amount_cents"`
	Status        string    `json:"status"`
	PaymentMethod string    `json:"payment_method"`
	PaidAt        int64     `json:"paid_at,omitempty"`
	Remark        string    `json:"remark,omitempty"`
	CreatedAt     time.Time `json:"created_at"`
	UpdatedAt     time.Time `json:"updated_at"`
}

type RedeemCode struct {
	ID           int64     `json:"id"`
	Code         string    `json:"code"`
	PlanID       int64     `json:"plan_id,omitempty"`
	Tokens       int64     `json:"tokens,omitempty"`
	Days         int       `json:"days,omitempty"`
	Batch        string    `json:"batch,omitempty"`
	Status       string    `json:"status"`
	UsedByUserID int64     `json:"used_by_user_id,omitempty"`
	UsedAt       int64     `json:"used_at,omitempty"`
	ExpiresAt    int64     `json:"expires_at,omitempty"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
}

func (s *Store) loadBilling() error {
	if err := s.queryRows(`SELECT id,name,description,price_cents,token_quota,duration_days,status,created_at,updated_at FROM plans`, func(rows *sql.Rows) error {
		p := &Plan{}
		var created, updated int64
		if err := rows.Scan(&p.ID, &p.Name, &p.Description, &p.PriceCents, &p.TokenQuota, &p.DurationDays, &p.Status, &created, &updated); err != nil {
			return err
		}
		p.CreatedAt, p.UpdatedAt = fromUnix(created), fromUnix(updated)
		s.data.Plans = append(s.data.Plans, p)
		return nil
	}); err != nil {
		return err
	}
	if err := s.queryRows(`SELECT id,user_id,plan_id,status,token_quota,used_tokens,start_at,end_at,created_at,updated_at FROM subscriptions`, func(rows *sql.Rows) error {
		x := &Subscription{}
		var created, updated int64
		if err := rows.Scan(&x.ID, &x.UserID, &x.PlanID, &x.Status, &x.TokenQuota, &x.UsedTokens, &x.StartAt, &x.EndAt, &created, &updated); err != nil {
			return err
		}
		x.CreatedAt, x.UpdatedAt = fromUnix(created), fromUnix(updated)
		s.data.Subscriptions = append(s.data.Subscriptions, x)
		return nil
	}); err != nil {
		return err
	}
	if err := s.queryRows(`SELECT id,order_no,user_id,plan_id,amount_cents,status,payment_method,paid_at,remark,created_at,updated_at FROM orders`, func(rows *sql.Rows) error {
		x := &Order{}
		var created, updated int64
		if err := rows.Scan(&x.ID, &x.OrderNo, &x.UserID, &x.PlanID, &x.AmountCents, &x.Status, &x.PaymentMethod, &x.PaidAt, &x.Remark, &created, &updated); err != nil {
			return err
		}
		x.CreatedAt, x.UpdatedAt = fromUnix(created), fromUnix(updated)
		s.data.Orders = append(s.data.Orders, x)
		return nil
	}); err != nil {
		return err
	}
	return s.queryRows(`SELECT id,code,plan_id,tokens,days,batch,status,used_by_user_id,used_at,expires_at,created_at,updated_at FROM redeem_codes`, func(rows *sql.Rows) error {
		x := &RedeemCode{}
		var created, updated int64
		if err := rows.Scan(&x.ID, &x.Code, &x.PlanID, &x.Tokens, &x.Days, &x.Batch, &x.Status, &x.UsedByUserID, &x.UsedAt, &x.ExpiresAt, &created, &updated); err != nil {
			return err
		}
		x.CreatedAt, x.UpdatedAt = fromUnix(created), fromUnix(updated)
		s.data.RedeemCodes = append(s.data.RedeemCodes, x)
		return nil
	})
}

func saveBillingTx(tx *sql.Tx, d *Data) error {
	if _, err := tx.Exec(`DELETE FROM plans`); err != nil {
		return err
	}
	for _, p := range d.Plans {
		if _, err := tx.Exec(`INSERT INTO plans(id,name,description,price_cents,token_quota,duration_days,status,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?)`,
			p.ID, p.Name, p.Description, p.PriceCents, p.TokenQuota, p.DurationDays, p.Status, unix(p.CreatedAt), unix(p.UpdatedAt)); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(`DELETE FROM subscriptions`); err != nil {
		return err
	}
	for _, x := range d.Subscriptions {
		if _, err := tx.Exec(`INSERT INTO subscriptions(id,user_id,plan_id,status,token_quota,used_tokens,start_at,end_at,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?)`,
			x.ID, x.UserID, x.PlanID, x.Status, x.TokenQuota, x.UsedTokens, x.StartAt, x.EndAt, unix(x.CreatedAt), unix(x.UpdatedAt)); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(`DELETE FROM orders`); err != nil {
		return err
	}
	for _, x := range d.Orders {
		if _, err := tx.Exec(`INSERT INTO orders(id,order_no,user_id,plan_id,amount_cents,status,payment_method,paid_at,remark,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?)`,
			x.ID, x.OrderNo, x.UserID, x.PlanID, x.AmountCents, x.Status, x.PaymentMethod, x.PaidAt, x.Remark, unix(x.CreatedAt), unix(x.UpdatedAt)); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(`DELETE FROM redeem_codes`); err != nil {
		return err
	}
	for _, x := range d.RedeemCodes {
		if _, err := tx.Exec(`INSERT INTO redeem_codes(id,code,plan_id,tokens,days,batch,status,used_by_user_id,used_at,expires_at,created_at,updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`,
			x.ID, x.Code, x.PlanID, x.Tokens, x.Days, x.Batch, x.Status, x.UsedByUserID, x.UsedAt, x.ExpiresAt, unix(x.CreatedAt), unix(x.UpdatedAt)); err != nil {
			return err
		}
	}
	return nil
}

// ─── 套餐 CRUD ──────────────────────────────────────────────────────────────

func (s *Store) ListPlans() []*Plan {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]*Plan, 0, len(s.data.Plans))
	for _, p := range s.data.Plans {
		cp := *p
		out = append(out, &cp)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func (s *Store) GetPlan(id int64) *Plan {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, p := range s.data.Plans {
		if p.ID == id {
			cp := *p
			return &cp
		}
	}
	return nil
}

type PlanInput struct {
	Name         string `json:"name"`
	Description  string `json:"description"`
	PriceCents   int64  `json:"price_cents"`
	TokenQuota   int64  `json:"token_quota"`
	DurationDays int    `json:"duration_days"`
	Status       string `json:"status"`
}

func (s *Store) CreatePlan(in PlanInput) (*Plan, error) {
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" {
		return nil, fmt.Errorf("plan name is required")
	}
	if in.DurationDays <= 0 {
		in.DurationDays = 30
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	p := &Plan{ID: s.nextIDLocked(), Name: in.Name, Description: strings.TrimSpace(in.Description), PriceCents: in.PriceCents, TokenQuota: in.TokenQuota, DurationDays: in.DurationDays, Status: normalizeStatus(in.Status, StatusActive), CreatedAt: now, UpdatedAt: now}
	s.data.Plans = append(s.data.Plans, p)
	if err := s.saveLocked(); err != nil {
		return nil, err
	}
	cp := *p
	return &cp, nil
}

func (s *Store) UpdatePlan(id int64, in PlanInput) (*Plan, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var target *Plan
	for _, p := range s.data.Plans {
		if p.ID == id {
			target = p
			break
		}
	}
	if target == nil {
		return nil, fmt.Errorf("plan %d not found", id)
	}
	if v := strings.TrimSpace(in.Name); v != "" {
		target.Name = v
	}
	target.Description = strings.TrimSpace(in.Description)
	if in.PriceCents >= 0 {
		target.PriceCents = in.PriceCents
	}
	if in.TokenQuota >= 0 {
		target.TokenQuota = in.TokenQuota
	}
	if in.DurationDays > 0 {
		target.DurationDays = in.DurationDays
	}
	if v := strings.TrimSpace(in.Status); v != "" {
		target.Status = normalizeStatus(v, target.Status)
	}
	target.UpdatedAt = time.Now()
	if err := s.saveLocked(); err != nil {
		return nil, err
	}
	cp := *target
	return &cp, nil
}

func (s *Store) DeletePlan(id int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	idx := -1
	for i, p := range s.data.Plans {
		if p.ID == id {
			idx = i
			break
		}
	}
	if idx < 0 {
		return fmt.Errorf("plan %d not found", id)
	}
	s.data.Plans = append(s.data.Plans[:idx], s.data.Plans[idx+1:]...)
	return s.saveLocked()
}

// ─── 订阅 / 额度 ────────────────────────────────────────────────────────────

func (s *Store) ListSubscriptions(userID int64) []*Subscription {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]*Subscription, 0)
	for _, x := range s.data.Subscriptions {
		if userID > 0 && x.UserID != userID {
			continue
		}
		cp := *x
		out = append(out, &cp)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID > out[j].ID })
	return out
}

// activeSubscriptionLocked 取用户当前有效且未用尽的订阅（优先最早到期）。
func (s *Store) activeSubscriptionLocked(userID int64, now int64) *Subscription {
	var best *Subscription
	for _, x := range s.data.Subscriptions {
		if x.UserID != userID || x.Status != StatusActive {
			continue
		}
		if x.EndAt > 0 && x.EndAt <= now {
			continue
		}
		if x.TokenQuota > 0 && x.UsedTokens >= x.TokenQuota {
			continue
		}
		if best == nil || x.EndAt < best.EndAt {
			best = x
		}
	}
	return best
}

func (s *Store) activateSubscriptionLocked(userID int64, plan *Plan, tokens int64, days int) *Subscription {
	now := time.Now()
	nowUnix := now.Unix()
	if days <= 0 {
		days = 30
	}
	if tokens <= 0 && plan != nil {
		tokens = plan.TokenQuota
	}
	startAt := nowUnix
	endAt := now.AddDate(0, 0, days).Unix()
	// 已有同套餐有效订阅时顺延时长并叠加额度
	if plan != nil {
		for _, x := range s.data.Subscriptions {
			if x.UserID == userID && x.PlanID == plan.ID && x.Status == StatusActive && (x.EndAt == 0 || x.EndAt > nowUnix) {
				x.TokenQuota += tokens
				if x.EndAt > endAt {
					endAt = x.EndAt + int64(days)*24*3600
				}
				x.EndAt = endAt
				x.UpdatedAt = now
				return x
			}
		}
	}
	sub := &Subscription{ID: s.nextIDLocked(), UserID: userID, PlanID: 0, Status: StatusActive, TokenQuota: tokens, UsedTokens: 0, StartAt: startAt, EndAt: endAt, CreatedAt: now, UpdatedAt: now}
	if plan != nil {
		sub.PlanID = plan.ID
	}
	s.data.Subscriptions = append(s.data.Subscriptions, sub)
	return sub
}

// QuotaState 返回用户额度状态：hasQuota 表示用户受额度约束（有订阅或充值/已用量），remaining 为剩余 token。
func (s *Store) QuotaState(userID int64) (hasQuota bool, remaining int64, sub *Subscription) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var user *User
	for _, u := range s.data.Users {
		if u.ID == userID {
			user = u
			break
		}
	}
	if user == nil {
		return false, 0, nil
	}
	now := time.Now().Unix()
	sub = s.activeSubscriptionLocked(userID, now)
	subRemaining := int64(0)
	if sub != nil && sub.TokenQuota > 0 {
		subRemaining = sub.TokenQuota - sub.UsedTokens
		if subRemaining < 0 {
			subRemaining = 0
		}
	}
	remaining = user.BalanceTokens + subRemaining
	// 仅当用户拥有订阅（含已过期/已用尽）或余额时视为受额度约束；
	// 从未订阅过的管理员/普通用户不受用户级额度限制（由 API Key 自身 quota 控制）。
	hasSubscription := false
	for _, item := range s.data.Subscriptions {
		if item.UserID == userID {
			hasSubscription = true
			break
		}
	}
	hasQuota = hasSubscription || user.BalanceTokens > 0
	return hasQuota, remaining, copySub(sub)
}

func copySub(x *Subscription) *Subscription {
	if x == nil {
		return nil
	}
	cp := *x
	return &cp
}

// ConsumeUserTokens 记录用户 token 用量并扣减订阅/余额；返回实际扣减数量。
func (s *Store) ConsumeUserTokens(userID int64, tokens int64) int64 {
	if userID <= 0 || tokens <= 0 {
		return 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var user *User
	for _, u := range s.data.Users {
		if u.ID == userID {
			user = u
			break
		}
	}
	if user == nil {
		return 0
	}
	user.UsedTokens += tokens
	remaining := tokens
	now := time.Now().Unix()
	for remaining > 0 {
		sub := s.activeSubscriptionLocked(userID, now)
		if sub == nil {
			break
		}
		if sub.TokenQuota <= 0 {
			// 不限额订阅
			break
		}
		avail := sub.TokenQuota - sub.UsedTokens
		if avail <= 0 {
			break
		}
		use := remaining
		if use > avail {
			use = avail
		}
		sub.UsedTokens += use
		sub.UpdatedAt = time.Now()
		remaining -= use
		if sub.TokenQuota > 0 && sub.UsedTokens >= sub.TokenQuota {
			// 继续循环取下一条订阅/余额
			continue
		}
	}
	if remaining > 0 && user.BalanceTokens > 0 {
		use := remaining
		if use > user.BalanceTokens {
			use = user.BalanceTokens
		}
		user.BalanceTokens -= use
		remaining -= use
	}
	user.UpdatedAt = time.Now()
	_ = s.saveLocked()
	return tokens - remaining
}

// ─── 订单 ───────────────────────────────────────────────────────────────────

func (s *Store) ListOrders(userID int64) []*Order {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]*Order, 0)
	for _, x := range s.data.Orders {
		if userID > 0 && x.UserID != userID {
			continue
		}
		cp := *x
		out = append(out, &cp)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID > out[j].ID })
	return out
}

func (s *Store) GetOrder(id int64) *Order {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, x := range s.data.Orders {
		if x.ID == id {
			cp := *x
			return &cp
		}
	}
	return nil
}

func (s *Store) CreateOrder(userID, planID int64, method, remark string) (*Order, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var plan *Plan
	for _, p := range s.data.Plans {
		if p.ID == planID {
			plan = p
			break
		}
	}
	if plan == nil {
		return nil, fmt.Errorf("plan %d not found", planID)
	}
	if plan.Status != StatusActive {
		return nil, fmt.Errorf("plan is disabled")
	}
	now := time.Now()
	if strings.TrimSpace(method) == "" {
		method = "mock"
	}
	o := &Order{
		ID: s.nextIDLocked(), OrderNo: fmt.Sprintf("ORD%d%04d", now.Unix(), s.data.NextID%10000),
		UserID: userID, PlanID: planID, AmountCents: plan.PriceCents, Status: "pending",
		PaymentMethod: strings.TrimSpace(method), Remark: strings.TrimSpace(remark), CreatedAt: now, UpdatedAt: now,
	}
	s.data.Orders = append(s.data.Orders, o)
	if err := s.saveLocked(); err != nil {
		return nil, err
	}
	cp := *o
	return &cp, nil
}

// PayOrder 将订单标记为已支付并激活对应套餐订阅（mock/manual 支付回调入口）。
func (s *Store) PayOrder(id int64) (*Order, *Subscription, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var target *Order
	for _, o := range s.data.Orders {
		if o.ID == id {
			target = o
			break
		}
	}
	if target == nil {
		return nil, nil, fmt.Errorf("order %d not found", id)
	}
	if target.Status == "paid" {
		return nil, nil, fmt.Errorf("order already paid")
	}
	if target.Status == "cancelled" || target.Status == "refunded" {
		return nil, nil, fmt.Errorf("order is %s", target.Status)
	}
	var plan *Plan
	for _, p := range s.data.Plans {
		if p.ID == target.PlanID {
			plan = p
			break
		}
	}
	if plan == nil {
		return nil, nil, fmt.Errorf("plan %d not found", target.PlanID)
	}
	now := time.Now()
	target.Status = "paid"
	target.PaidAt = now.Unix()
	target.UpdatedAt = now
	sub := s.activateSubscriptionLocked(target.UserID, plan, plan.TokenQuota, plan.DurationDays)
	if err := s.saveLocked(); err != nil {
		return nil, nil, err
	}
	ocp, scp := *target, *sub
	return &ocp, &scp, nil
}

func (s *Store) UpdateOrderStatus(id int64, status, remark string) (*Order, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, o := range s.data.Orders {
		if o.ID == id {
			if status != "" {
				o.Status = strings.ToLower(strings.TrimSpace(status))
			}
			if remark != "" {
				o.Remark = strings.TrimSpace(remark)
			}
			o.UpdatedAt = time.Now()
			if err := s.saveLocked(); err != nil {
				return nil, err
			}
			cp := *o
			return &cp, nil
		}
	}
	return nil, fmt.Errorf("order %d not found", id)
}

// ─── 兑换码 ─────────────────────────────────────────────────────────────────

func (s *Store) ListRedeemCodes() []*RedeemCode {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]*RedeemCode, 0, len(s.data.RedeemCodes))
	for _, x := range s.data.RedeemCodes {
		cp := *x
		out = append(out, &cp)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID > out[j].ID })
	return out
}

func (s *Store) GetRedeemCode(id int64) *RedeemCode {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, x := range s.data.RedeemCodes {
		if x.ID == id {
			cp := *x
			return &cp
		}
	}
	return nil
}

type RedeemCodeInput struct {
	PlanID    int64  `json:"plan_id"`
	Tokens    int64  `json:"tokens"`
	Days      int    `json:"days"`
	Count     int    `json:"count"`
	Batch     string `json:"batch"`
	ExpiresAt int64  `json:"expires_at"`
}

// CreateRedeemCodes 批量生成兑换码；未指定 plan 时按 tokens+days 直接发额度。
func (s *Store) CreateRedeemCodes(in RedeemCodeInput) ([]*RedeemCode, error) {
	if in.Count <= 0 {
		in.Count = 1
	}
	if in.Count > 200 {
		return nil, fmt.Errorf("count must be <= 200")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var plan *Plan
	if in.PlanID > 0 {
		for _, p := range s.data.Plans {
			if p.ID == in.PlanID {
				plan = p
				break
			}
		}
		if plan == nil {
			return nil, fmt.Errorf("plan %d not found", in.PlanID)
		}
		if in.Tokens <= 0 {
			in.Tokens = plan.TokenQuota
		}
		if in.Days <= 0 {
			in.Days = plan.DurationDays
		}
	}
	if in.Tokens <= 0 && in.Days <= 0 && plan == nil {
		return nil, fmt.Errorf("tokens, days or plan_id is required")
	}
	if in.Days <= 0 {
		in.Days = 30
	}
	now := time.Now()
	out := make([]*RedeemCode, 0, in.Count)
	for i := 0; i < in.Count; i++ {
		rc := &RedeemCode{
			ID: s.nextIDLocked(), Code: "RC-" + strings.ToUpper(RandomToken(8)),
			PlanID: in.PlanID, Tokens: in.Tokens, Days: in.Days, Batch: strings.TrimSpace(in.Batch),
			Status: "unused", ExpiresAt: in.ExpiresAt, CreatedAt: now, UpdatedAt: now,
		}
		s.data.RedeemCodes = append(s.data.RedeemCodes, rc)
		cp := *rc
		out = append(out, &cp)
	}
	if err := s.saveLocked(); err != nil {
		return nil, err
	}
	return out, nil
}

func (s *Store) UpdateRedeemCodeStatus(id int64, status string) (*RedeemCode, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, x := range s.data.RedeemCodes {
		if x.ID == id {
			st := strings.ToLower(strings.TrimSpace(status))
			if st != "unused" && st != "disabled" && st != "used" {
				return nil, fmt.Errorf("invalid status")
			}
			x.Status = st
			x.UpdatedAt = time.Now()
			if err := s.saveLocked(); err != nil {
				return nil, err
			}
			cp := *x
			return &cp, nil
		}
	}
	return nil, fmt.Errorf("redeem code %d not found", id)
}

func (s *Store) DeleteRedeemCode(id int64) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, x := range s.data.RedeemCodes {
		if x.ID == id {
			s.data.RedeemCodes = append(s.data.RedeemCodes[:i], s.data.RedeemCodes[i+1:]...)
			return s.saveLocked()
		}
	}
	return fmt.Errorf("redeem code %d not found", id)
}

// RedeemCodeForUser 用户兑换兑换码：创建/叠加订阅额度。
func (s *Store) RedeemCodeForUser(userID int64, code string) (*Subscription, *RedeemCode, error) {
	code = strings.TrimSpace(code)
	if code == "" {
		return nil, nil, fmt.Errorf("code is required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	var target *RedeemCode
	for _, x := range s.data.RedeemCodes {
		if strings.EqualFold(x.Code, code) {
			target = x
			break
		}
	}
	if target == nil {
		return nil, nil, fmt.Errorf("invalid redeem code")
	}
	if target.Status != "unused" {
		return nil, nil, fmt.Errorf("redeem code is %s", target.Status)
	}
	if target.ExpiresAt > 0 && target.ExpiresAt < now.Unix() {
		return nil, nil, fmt.Errorf("redeem code has expired")
	}
	var plan *Plan
	if target.PlanID > 0 {
		for _, p := range s.data.Plans {
			if p.ID == target.PlanID {
				plan = p
				break
			}
		}
	}
	tokens := target.Tokens
	if tokens <= 0 && plan != nil {
		tokens = plan.TokenQuota
	}
	days := target.Days
	if days <= 0 && plan != nil {
		days = plan.DurationDays
	}
	sub := s.activateSubscriptionLocked(userID, plan, tokens, days)
	target.Status = "used"
	target.UsedByUserID = userID
	target.UsedAt = now.Unix()
	target.UpdatedAt = now
	if err := s.saveLocked(); err != nil {
		return nil, nil, err
	}
	rcp, scp := *target, *sub
	return &scp, &rcp, nil
}
