package main

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gin-gonic/gin"
)

const (
	PayrollDraft       = "草稿"
	PayrollCalculating = "计算中"
	PayrollReviewing   = "待复核"
	PayrollPendingPay  = "待发放"
	PayrollPaying      = "发放中"
	PayrollArchived    = "已归档"
)

var ErrPayrollInvalidTransition = fmt.Errorf("薪资周期状态不可推进")
var ErrPayrollLocked = fmt.Errorf("薪资周期已归档，禁止修改")

type PayrollPeriod struct {
	ID              string `json:"id"`
	Name            string `json:"name"`
	PeriodStart     string `json:"periodStart"`
	PeriodEnd       string `json:"periodEnd"`
	Status          string `json:"status"`
	EmployeeCount   int    `json:"employeeCount"`
	TotalGross      string `json:"totalGross"`
	TotalDeductions string `json:"totalDeductions"`
	TotalNet        string `json:"totalNet"`
	CreatedAt       string `json:"createdAt"`
	UpdatedAt       string `json:"updatedAt"`
}
type PayrollItem struct {
	ID           string `json:"id"`
	PeriodID     string `json:"periodId"`
	EmployeeID   string `json:"employeeId"`
	EmployeeName string `json:"employeeName"`
	Gross        string `json:"gross"`
	Deductions   string `json:"deductions"`
	Net          string `json:"net"`
	Variance     string `json:"variance"`
	Status       string `json:"status"`
}
type Attendance struct {
	ID            string `json:"id"`
	PeriodID      string `json:"periodId"`
	EmployeeID    string `json:"employeeId"`
	WorkDays      string `json:"workDays"`
	OvertimeHours string `json:"overtimeHours"`
	AbsenceDays   string `json:"absenceDays"`
	ImportedAt    string `json:"importedAt"`
}
type PayrollApproval struct {
	ID        string `json:"id"`
	PeriodID  string `json:"periodId"`
	Approver  string `json:"approver"`
	Action    string `json:"action"`
	Comment   string `json:"comment"`
	CreatedAt string `json:"createdAt"`
}
type PayBatch struct {
	ID            string `json:"id"`
	PeriodID      string `json:"periodId"`
	BatchNo       string `json:"batchNo"`
	Amount        string `json:"amount"`
	EmployeeCount int    `json:"employeeCount"`
	Status        string `json:"status"`
	PaidAt        string `json:"paidAt,omitempty"`
}
type PayrollAdjustment struct {
	ID         string `json:"id"`
	PeriodID   string `json:"periodId"`
	EmployeeID string `json:"employeeId"`
	Amount     string `json:"amount"`
	Reason     string `json:"reason"`
	CreatedAt  string `json:"createdAt"`
}
type PayrollEvent struct {
	ID         string `json:"id"`
	PeriodID   string `json:"periodId"`
	FromStatus string `json:"fromStatus"`
	ToStatus   string `json:"toStatus"`
	Actor      string `json:"actor"`
	Note       string `json:"note,omitempty"`
	CreatedAt  string `json:"createdAt"`
}
type PayrollPeriodDetail struct {
	PayrollPeriod
	Items       []PayrollItem       `json:"items"`
	Attendance  []Attendance        `json:"attendance"`
	Approvals   []PayrollApproval   `json:"approvals"`
	PayBatches  []PayBatch          `json:"payBatches"`
	Adjustments []PayrollAdjustment `json:"adjustments"`
	Events      []PayrollEvent      `json:"events"`
}
type CreatePayrollPeriodInput struct {
	Name          string `json:"name"`
	PeriodStart   string `json:"periodStart"`
	PeriodEnd     string `json:"periodEnd"`
	EmployeeCount int    `json:"employeeCount"`
}
type PayrollAdjustmentInput struct {
	EmployeeID string `json:"employeeId"`
	Amount     string `json:"amount"`
	Reason     string `json:"reason"`
}

type PayrollStore interface {
	ListPayrollPeriods(context.Context, int, int, string, string) ([]PayrollPeriod, int, error)
	GetPayrollDetail(context.Context, string) (PayrollPeriodDetail, error)
	CreatePayrollPeriod(context.Context, PayrollPeriod) (PayrollPeriod, error)
	CalculatePayroll(context.Context, string) error
	ReviewPayroll(context.Context, string) error
	PayPayroll(context.Context, string) error
	AddPayrollAdjustment(context.Context, string, PayrollAdjustmentInput) error
	ListPayrollEvents(context.Context, string) ([]PayrollEvent, error)
	GetPayrollItem(context.Context, string, string) (PayrollItem, error)
}

// selectPayrollStore keeps demo startup deterministic while routing production SQLStore through MySQL.
func selectPayrollStore(base CareStore) PayrollStore {
	if store, ok := base.(*SQLStore); ok && store.db != nil {
		return NewPayrollSQLStore(store.db)
	}
	return NewPayrollMemoryStore()
}

type PayrollMemoryStore struct {
	mu          sync.RWMutex
	seq         atomic.Uint64
	periods     map[string]PayrollPeriod
	items       map[string][]PayrollItem
	attendance  map[string][]Attendance
	approvals   map[string][]PayrollApproval
	batches     map[string][]PayBatch
	adjustments map[string][]PayrollAdjustment
	events      map[string][]PayrollEvent
}

func NewPayrollMemoryStore() *PayrollMemoryStore {
	s := &PayrollMemoryStore{periods: map[string]PayrollPeriod{}, items: map[string][]PayrollItem{}, attendance: map[string][]Attendance{}, approvals: map[string][]PayrollApproval{}, batches: map[string][]PayBatch{}, adjustments: map[string][]PayrollAdjustment{}, events: map[string][]PayrollEvent{}}
	s.seq.Store(100)
	for i, status := range []string{PayrollDraft, PayrollCalculating, PayrollReviewing, PayrollPendingPay, PayrollArchived} {
		id := fmt.Sprintf("PP-202607-%02d", i+1)
		now := nowUTC()
		s.periods[id] = PayrollPeriod{ID: id, Name: fmt.Sprintf("2026年%d月薪资", 7+i), PeriodStart: fmt.Sprintf("2026-%02d-01", 7+i), PeriodEnd: fmt.Sprintf("2026-%02d-31", 7+i), Status: status, EmployeeCount: 32 + i*8, TotalGross: fmt.Sprintf("%d.20", (i+8)*10000), TotalDeductions: fmt.Sprintf("%d.15", (i+8)*1200), TotalNet: fmt.Sprintf("%d.05", (i+8)*8800), CreatedAt: now, UpdatedAt: now}
		s.items[id] = []PayrollItem{{ID: id + "-I1", PeriodID: id, EmployeeID: "EMP-001", EmployeeName: "林晓雨", Gross: "12800.50", Deductions: "1280.05", Net: "11520.45", Variance: "120.35", Status: "待发放"}, {ID: id + "-I2", PeriodID: id, EmployeeID: "EMP-002", EmployeeName: "沈明远", Gross: "9800.00", Deductions: "980.00", Net: "8820.00", Variance: "0.00", Status: "待发放"}}
		s.attendance[id] = []Attendance{{ID: id + "-A1", PeriodID: id, EmployeeID: "EMP-001", WorkDays: "21.50", OvertimeHours: "8.00", AbsenceDays: "0.00", ImportedAt: now}, {ID: id + "-A2", PeriodID: id, EmployeeID: "EMP-002", WorkDays: "20.00", OvertimeHours: "2.50", AbsenceDays: "1.00", ImportedAt: now}}
		if status != PayrollDraft {
			s.events[id] = append(s.events[id], PayrollEvent{ID: id + "-E1", PeriodID: id, FromStatus: PayrollDraft, ToStatus: status, Actor: "系统", CreatedAt: now})
		}
	}
	return s
}
func (s *PayrollMemoryStore) next(prefix string) string {
	return fmt.Sprintf("%s-%d", prefix, s.seq.Add(1))
}
func (s *PayrollMemoryStore) get(id string) (PayrollPeriod, error) {
	p, ok := s.periods[id]
	if !ok {
		return PayrollPeriod{}, ErrNotFound
	}
	return p, nil
}
func (s *PayrollMemoryStore) transition(id, to, actor, note string) error {
	p, e := s.get(id)
	if e != nil {
		return e
	}
	if p.Status == to {
		return nil
	}
	allowed := map[string]map[string]bool{PayrollDraft: {PayrollCalculating: true}, PayrollCalculating: {PayrollReviewing: true}, PayrollReviewing: {PayrollPendingPay: true}, PayrollPendingPay: {PayrollPaying: true}, PayrollPaying: {PayrollArchived: true}}
	if !allowed[p.Status][to] {
		return ErrPayrollInvalidTransition
	}
	from := p.Status
	now := nowUTC()
	p.Status = to
	p.UpdatedAt = now
	s.periods[id] = p
	s.events[id] = append(s.events[id], PayrollEvent{ID: s.next("PPEV"), PeriodID: id, FromStatus: from, ToStatus: to, Actor: actor, Note: note, CreatedAt: now})
	return nil
}
func (s *PayrollMemoryStore) ListPayrollPeriods(_ context.Context, page, size int, keyword, status string) ([]PayrollPeriod, int, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := []PayrollPeriod{}
	for _, p := range s.periods {
		if status != "" && p.Status != status {
			continue
		}
		if keyword != "" && !strings.Contains(p.Name, keyword) && !strings.Contains(p.ID, keyword) {
			continue
		}
		out = append(out, p)
	}
	page, size = normalizePage(page, size)
	total := len(out)
	start := (page - 1) * size
	if start >= total {
		return []PayrollPeriod{}, total, nil
	}
	end := start + size
	if end > total {
		end = total
	}
	return out[start:end], total, nil
}
func (s *PayrollMemoryStore) GetPayrollDetail(_ context.Context, id string) (PayrollPeriodDetail, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	p, ok := s.periods[id]
	if !ok {
		return PayrollPeriodDetail{}, ErrNotFound
	}
	return PayrollPeriodDetail{PayrollPeriod: p, Items: append([]PayrollItem(nil), s.items[id]...), Attendance: append([]Attendance(nil), s.attendance[id]...), Approvals: append([]PayrollApproval(nil), s.approvals[id]...), PayBatches: append([]PayBatch(nil), s.batches[id]...), Adjustments: append([]PayrollAdjustment(nil), s.adjustments[id]...), Events: append([]PayrollEvent(nil), s.events[id]...)}, nil
}
func (s *PayrollMemoryStore) CreatePayrollPeriod(_ context.Context, p PayrollPeriod) (PayrollPeriod, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if p.ID == "" {
		p.ID = s.next("PP")
	}
	if p.Status == "" {
		p.Status = PayrollDraft
	}
	if p.CreatedAt == "" {
		p.CreatedAt = nowUTC()
	}
	p.UpdatedAt = p.CreatedAt
	s.periods[p.ID] = p
	s.events[p.ID] = append(s.events[p.ID], PayrollEvent{ID: s.next("PPEV"), PeriodID: p.ID, ToStatus: p.Status, Actor: "人事专员", CreatedAt: p.CreatedAt})
	for i := 0; i < p.EmployeeCount; i++ {
		s.items[p.ID] = append(s.items[p.ID], PayrollItem{ID: fmt.Sprintf("%s-I%d", p.ID, i+1), PeriodID: p.ID, EmployeeID: fmt.Sprintf("EMP-%03d", i+1), EmployeeName: fmt.Sprintf("员工%02d", i+1), Gross: "0.00", Deductions: "0.00", Net: "0.00", Variance: "0.00", Status: "待计算"})
	}
	return p, nil
}
func (s *PayrollMemoryStore) CalculatePayroll(_ context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, e := s.get(id)
	if e != nil {
		return e
	}
	if p.Status == PayrollArchived {
		return ErrPayrollLocked
	}
	if e = s.transition(id, PayrollCalculating, "薪酬引擎", "开始计算考勤与绩效"); e != nil {
		return e
	}
	for i, item := range s.items[id] {
		if item.Gross == "0.00" {
			item.Gross = "10800.00"
			item.Deductions = "1080.00"
			item.Net = "9720.00"
			item.Status = "待复核"
		}
		s.items[id][i] = item
	}
	return s.transition(id, PayrollReviewing, "薪酬引擎", "计算完成，等待复核")
}
func (s *PayrollMemoryStore) ReviewPayroll(_ context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if e := s.transition(id, PayrollPendingPay, "薪酬负责人", "差异已确认，锁定工资数据"); e != nil {
		return e
	}
	s.approvals[id] = append(s.approvals[id], PayrollApproval{ID: s.next("APP"), PeriodID: id, Approver: "薪酬负责人", Action: "通过", Comment: "差异已复核", CreatedAt: nowUTC()})
	return nil
}
func (s *PayrollMemoryStore) PayPayroll(_ context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, e := s.get(id)
	if e != nil {
		return e
	}
	if p.Status == PayrollPendingPay {
		if e = s.transition(id, PayrollPaying, "出纳", "已创建代发批次"); e != nil {
			return e
		}
		s.batches[id] = append(s.batches[id], PayBatch{ID: s.next("PAY"), PeriodID: id, BatchNo: fmt.Sprintf("PAY-%s", strings.ReplaceAll(id, "PP-", "")), Amount: p.TotalNet, EmployeeCount: p.EmployeeCount, Status: "发放中"})
		return nil
	}
	if p.Status == PayrollPaying {
		if e = s.transition(id, PayrollArchived, "出纳", "代发回执已确认"); e != nil {
			return e
		}
		if n := len(s.batches[id]); n > 0 {
			s.batches[id][n-1].Status = "已完成"
			s.batches[id][n-1].PaidAt = nowUTC()
		}
		return nil
	}
	return ErrPayrollInvalidTransition
}
func (s *PayrollMemoryStore) AddPayrollAdjustment(_ context.Context, id string, in PayrollAdjustmentInput) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, e := s.get(id)
	if e != nil {
		return e
	}
	if p.Status == PayrollArchived {
		return ErrPayrollLocked
	}
	if strings.TrimSpace(in.EmployeeID) == "" || strings.TrimSpace(in.Amount) == "" {
		return fmt.Errorf("%w: employeeId and amount required", ErrInvalidInput)
	}
	s.adjustments[id] = append(s.adjustments[id], PayrollAdjustment{ID: s.next("ADJ"), PeriodID: id, EmployeeID: in.EmployeeID, Amount: in.Amount, Reason: in.Reason, CreatedAt: nowUTC()})
	return nil
}
func (s *PayrollMemoryStore) ListPayrollEvents(_ context.Context, id string) ([]PayrollEvent, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if _, ok := s.periods[id]; !ok {
		return nil, ErrNotFound
	}
	return append([]PayrollEvent(nil), s.events[id]...), nil
}
func (s *PayrollMemoryStore) GetPayrollItem(_ context.Context, periodID, employeeID string) (PayrollItem, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, i := range s.items[periodID] {
		if i.EmployeeID == employeeID {
			return i, nil
		}
	}
	return PayrollItem{}, ErrNotFound
}

type PayrollService struct {
	store PayrollStore
	idem  idempotencyStore
}

func NewPayrollService(store PayrollStore, idem idempotencyStore) *PayrollService {
	return &PayrollService{store: store, idem: idem}
}
func (s *PayrollService) once(ctx context.Context, key, prefix, id string, action func() (string, error)) (PayrollPeriod, error) {
	if strings.TrimSpace(key) == "" {
		return PayrollPeriod{}, ErrMissingIdempotencyKey
	}
	rk := prefix + ":" + id + ":" + key
	if old, ok, e := s.idem.Get(ctx, rk); e != nil {
		return PayrollPeriod{}, e
	} else if ok {
		d, e := s.store.GetPayrollDetail(ctx, old)
		return d.PayrollPeriod, e
	}
	release, e := s.idem.Lock(ctx, rk, 10*time.Second)
	if e != nil {
		return PayrollPeriod{}, e
	}
	defer release()
	if old, ok, e := s.idem.Get(ctx, rk); e != nil {
		return PayrollPeriod{}, e
	} else if ok {
		d, e := s.store.GetPayrollDetail(ctx, old)
		return d.PayrollPeriod, e
	}
	rid, e := action()
	if e != nil {
		return PayrollPeriod{}, e
	}
	if e = s.idem.Set(ctx, rk, rid, 24*time.Hour); e != nil {
		return PayrollPeriod{}, e
	}
	d, e := s.store.GetPayrollDetail(ctx, rid)
	return d.PayrollPeriod, e
}
func (s *PayrollService) CreatePayrollPeriod(ctx context.Context, in CreatePayrollPeriodInput, key string) (PayrollPeriod, error) {
	if strings.TrimSpace(in.Name) == "" {
		return PayrollPeriod{}, fmt.Errorf("%w: name required", ErrInvalidInput)
	}
	return s.once(ctx, key, "payroll:create", "", func() (string, error) {
		p, e := s.store.CreatePayrollPeriod(ctx, PayrollPeriod{Name: in.Name, PeriodStart: in.PeriodStart, PeriodEnd: in.PeriodEnd, EmployeeCount: in.EmployeeCount})
		return p.ID, e
	})
}
func (s *PayrollService) mutate(ctx context.Context, id, key, prefix string, fn func() error) (PayrollPeriod, error) {
	return s.once(ctx, key, prefix, id, func() (string, error) {
		if e := fn(); e != nil {
			return "", e
		}
		return id, nil
	})
}
func (s *PayrollService) CalculatePayroll(ctx context.Context, id, key string) (PayrollPeriod, error) {
	return s.mutate(ctx, id, key, "payroll:calculate", func() error { return s.store.CalculatePayroll(ctx, id) })
}
func (s *PayrollService) ReviewPayroll(ctx context.Context, id, key string) (PayrollPeriod, error) {
	return s.mutate(ctx, id, key, "payroll:review", func() error { return s.store.ReviewPayroll(ctx, id) })
}
func (s *PayrollService) PayPayroll(ctx context.Context, id, key string) (PayrollPeriod, error) {
	return s.mutate(ctx, id, key, "payroll:pay", func() error { return s.store.PayPayroll(ctx, id) })
}
func (s *PayrollService) AddPayrollAdjustment(ctx context.Context, id string, in PayrollAdjustmentInput, key string) (PayrollPeriod, error) {
	return s.mutate(ctx, id, key, "payroll:adjustment", func() error { return s.store.AddPayrollAdjustment(ctx, id, in) })
}

func registerPayrollRoutes(api *gin.RouterGroup, svc *PayrollService) {
	api.GET("/payroll-periods", func(c *gin.Context) {
		page, size := pageParams(c)
		list, total, e := svc.store.ListPayrollPeriods(c.Request.Context(), page, size, c.Query("keyword"), c.Query("status"))
		if e != nil {
			fail(c, e)
			return
		}
		respond(c, http.StatusOK, pageData(list, total, page, size))
	})
	api.GET("/payroll-periods/:id", func(c *gin.Context) {
		d, e := svc.store.GetPayrollDetail(c.Request.Context(), c.Param("id"))
		if e != nil {
			fail(c, e)
			return
		}
		respond(c, http.StatusOK, d)
	})
	api.GET("/payroll-periods/:id/events", func(c *gin.Context) {
		ev, e := svc.store.ListPayrollEvents(c.Request.Context(), c.Param("id"))
		if e != nil {
			fail(c, e)
			return
		}
		respond(c, http.StatusOK, gin.H{"list": ev, "total": len(ev)})
	})
	api.POST("/payroll-periods", func(c *gin.Context) {
		var in CreatePayrollPeriodInput
		if e := c.ShouldBindJSON(&in); e != nil {
			fail(c, e)
			return
		}
		p, e := svc.CreatePayrollPeriod(c.Request.Context(), in, c.GetHeader("Idempotency-Key"))
		if e != nil {
			fail(c, e)
			return
		}
		respond(c, http.StatusCreated, p)
	})
	api.POST("/payroll-periods/:id/calculate", func(c *gin.Context) {
		p, e := svc.CalculatePayroll(c.Request.Context(), c.Param("id"), c.GetHeader("Idempotency-Key"))
		if e != nil {
			fail(c, e)
			return
		}
		respond(c, http.StatusOK, p)
	})
	api.POST("/payroll-periods/:id/review", func(c *gin.Context) {
		p, e := svc.ReviewPayroll(c.Request.Context(), c.Param("id"), c.GetHeader("Idempotency-Key"))
		if e != nil {
			fail(c, e)
			return
		}
		respond(c, http.StatusOK, p)
	})
	api.POST("/payroll-periods/:id/pay", func(c *gin.Context) {
		p, e := svc.PayPayroll(c.Request.Context(), c.Param("id"), c.GetHeader("Idempotency-Key"))
		if e != nil {
			fail(c, e)
			return
		}
		respond(c, http.StatusOK, p)
	})
	api.POST("/payroll-periods/:id/adjustments", func(c *gin.Context) {
		var in PayrollAdjustmentInput
		if e := c.ShouldBindJSON(&in); e != nil {
			fail(c, fmt.Errorf("%w: %v", ErrInvalidInput, e))
			return
		}
		p, e := svc.AddPayrollAdjustment(c.Request.Context(), c.Param("id"), in, c.GetHeader("Idempotency-Key"))
		if e != nil {
			fail(c, e)
			return
		}
		respond(c, http.StatusOK, p)
	})
}
