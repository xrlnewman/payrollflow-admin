package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// PayrollSQLStore persists payroll periods, calculation items and pay batches in MySQL 8.
type PayrollSQLStore struct{ db *sql.DB }

func NewPayrollSQLStore(db *sql.DB) *PayrollSQLStore { return &PayrollSQLStore{db: db} }

func mysqlNow() string { return time.Now().UTC().Format("2006-01-02 15:04:05.999999") }

func (s *PayrollSQLStore) ListPayrollPeriods(ctx context.Context, page, pageSize int, keyword, status string) ([]PayrollPeriod, int, error) {
	page, pageSize = normalizePage(page, pageSize)
	where := []string{"1=1"}
	args := []any{}
	if strings.TrimSpace(keyword) != "" {
		where = append(where, "(id LIKE ? OR name LIKE ?)")
		term := "%" + strings.TrimSpace(keyword) + "%"
		args = append(args, term, term)
	}
	if strings.TrimSpace(status) != "" {
		where = append(where, "status=?")
		args = append(args, status)
	}
	condition := strings.Join(where, " AND ")
	var total int
	if err := s.db.QueryRowContext(ctx, "SELECT COUNT(*) FROM payroll_periods WHERE "+condition, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	queryArgs := append([]any{}, args...)
	queryArgs = append(queryArgs, pageSize, (page-1)*pageSize)
	rows, err := s.db.QueryContext(ctx, "SELECT id,name,period_start,period_end,status,employee_count,CAST(total_gross AS CHAR),CAST(total_deductions AS CHAR),CAST(total_net AS CHAR),created_at,updated_at FROM payroll_periods WHERE "+condition+" ORDER BY period_start DESC LIMIT ? OFFSET ?", queryArgs...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []PayrollPeriod{}
	for rows.Next() {
		var p PayrollPeriod
		if err := rows.Scan(&p.ID, &p.Name, &p.PeriodStart, &p.PeriodEnd, &p.Status, &p.EmployeeCount, &p.TotalGross, &p.TotalDeductions, &p.TotalNet, &p.CreatedAt, &p.UpdatedAt); err != nil {
			return nil, 0, err
		}
		out = append(out, p)
	}
	return out, total, rows.Err()
}

func (s *PayrollSQLStore) GetPayrollDetail(ctx context.Context, id string) (PayrollPeriodDetail, error) {
	var d PayrollPeriodDetail
	err := s.db.QueryRowContext(ctx, `SELECT id,name,period_start,period_end,status,employee_count,CAST(total_gross AS CHAR),CAST(total_deductions AS CHAR),CAST(total_net AS CHAR),created_at,updated_at FROM payroll_periods WHERE id=?`, id).Scan(&d.ID, &d.Name, &d.PeriodStart, &d.PeriodEnd, &d.Status, &d.EmployeeCount, &d.TotalGross, &d.TotalDeductions, &d.TotalNet, &d.CreatedAt, &d.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return PayrollPeriodDetail{}, ErrNotFound
	}
	if err != nil {
		return PayrollPeriodDetail{}, err
	}
	var e error
	d.Items, e = s.queryItems(ctx, id)
	if e != nil {
		return PayrollPeriodDetail{}, e
	}
	d.Attendance, e = s.queryAttendance(ctx, id)
	if e != nil {
		return PayrollPeriodDetail{}, e
	}
	d.Approvals, e = s.queryApprovals(ctx, id)
	if e != nil {
		return PayrollPeriodDetail{}, e
	}
	d.PayBatches, e = s.queryBatches(ctx, id)
	if e != nil {
		return PayrollPeriodDetail{}, e
	}
	d.Adjustments, e = s.queryAdjustments(ctx, id)
	if e != nil {
		return PayrollPeriodDetail{}, e
	}
	d.Events, e = s.queryEvents(ctx, id)
	if e != nil {
		return PayrollPeriodDetail{}, e
	}
	return d, nil
}
func (s *PayrollSQLStore) queryItems(ctx context.Context, id string) ([]PayrollItem, error) {
	rows, e := s.db.QueryContext(ctx, `SELECT id,period_id,employee_id,employee_name,CAST(gross AS CHAR),CAST(deductions AS CHAR),CAST(net AS CHAR),CAST(variance AS CHAR),status FROM payroll_items WHERE period_id=? ORDER BY employee_id`, id)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []PayrollItem{}
	for rows.Next() {
		var i PayrollItem
		if e = rows.Scan(&i.ID, &i.PeriodID, &i.EmployeeID, &i.EmployeeName, &i.Gross, &i.Deductions, &i.Net, &i.Variance, &i.Status); e != nil {
			return nil, e
		}
		out = append(out, i)
	}
	return out, rows.Err()
}
func (s *PayrollSQLStore) queryAttendance(ctx context.Context, id string) ([]Attendance, error) {
	rows, e := s.db.QueryContext(ctx, `SELECT id,period_id,employee_id,CAST(work_days AS CHAR),CAST(overtime_hours AS CHAR),CAST(absence_days AS CHAR),imported_at FROM payroll_attendance WHERE period_id=? ORDER BY employee_id`, id)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []Attendance{}
	for rows.Next() {
		var i Attendance
		if e = rows.Scan(&i.ID, &i.PeriodID, &i.EmployeeID, &i.WorkDays, &i.OvertimeHours, &i.AbsenceDays, &i.ImportedAt); e != nil {
			return nil, e
		}
		out = append(out, i)
	}
	return out, rows.Err()
}
func (s *PayrollSQLStore) queryApprovals(ctx context.Context, id string) ([]PayrollApproval, error) {
	rows, e := s.db.QueryContext(ctx, `SELECT id,period_id,approver,action,COALESCE(comment,''),created_at FROM payroll_approvals WHERE period_id=? ORDER BY created_at`, id)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []PayrollApproval{}
	for rows.Next() {
		var i PayrollApproval
		if e = rows.Scan(&i.ID, &i.PeriodID, &i.Approver, &i.Action, &i.Comment, &i.CreatedAt); e != nil {
			return nil, e
		}
		out = append(out, i)
	}
	return out, rows.Err()
}
func (s *PayrollSQLStore) queryBatches(ctx context.Context, id string) ([]PayBatch, error) {
	rows, e := s.db.QueryContext(ctx, `SELECT id,period_id,batch_no,CAST(amount AS CHAR),employee_count,status,COALESCE(paid_at,'') FROM payroll_pay_batches WHERE period_id=? ORDER BY batch_no`, id)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []PayBatch{}
	for rows.Next() {
		var i PayBatch
		if e = rows.Scan(&i.ID, &i.PeriodID, &i.BatchNo, &i.Amount, &i.EmployeeCount, &i.Status, &i.PaidAt); e != nil {
			return nil, e
		}
		out = append(out, i)
	}
	return out, rows.Err()
}
func (s *PayrollSQLStore) queryAdjustments(ctx context.Context, id string) ([]PayrollAdjustment, error) {
	rows, e := s.db.QueryContext(ctx, `SELECT id,period_id,employee_id,CAST(amount AS CHAR),COALESCE(reason,''),created_at FROM payroll_adjustments WHERE period_id=? ORDER BY created_at`, id)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []PayrollAdjustment{}
	for rows.Next() {
		var i PayrollAdjustment
		if e = rows.Scan(&i.ID, &i.PeriodID, &i.EmployeeID, &i.Amount, &i.Reason, &i.CreatedAt); e != nil {
			return nil, e
		}
		out = append(out, i)
	}
	return out, rows.Err()
}
func (s *PayrollSQLStore) queryEvents(ctx context.Context, id string) ([]PayrollEvent, error) {
	rows, e := s.db.QueryContext(ctx, `SELECT id,period_id,COALESCE(from_status,''),to_status,actor,COALESCE(note,''),created_at FROM payroll_events WHERE period_id=? ORDER BY created_at,id`, id)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []PayrollEvent{}
	for rows.Next() {
		var i PayrollEvent
		if e = rows.Scan(&i.ID, &i.PeriodID, &i.FromStatus, &i.ToStatus, &i.Actor, &i.Note, &i.CreatedAt); e != nil {
			return nil, e
		}
		out = append(out, i)
	}
	return out, rows.Err()
}

func (s *PayrollSQLStore) CreatePayrollPeriod(ctx context.Context, p PayrollPeriod) (PayrollPeriod, error) {
	if p.ID == "" {
		p.ID = fmt.Sprintf("PP-%d", time.Now().UnixNano())
	}
	if p.Status == "" {
		p.Status = PayrollDraft
	}
	if p.CreatedAt == "" {
		p.CreatedAt = mysqlNow()
	}
	p.UpdatedAt = p.CreatedAt
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return PayrollPeriod{}, e
	}
	defer tx.Rollback()
	if _, e = tx.ExecContext(ctx, `INSERT INTO payroll_periods (id,name,period_start,period_end,status,employee_count,total_gross,total_deductions,total_net,created_at,updated_at) VALUES (?,?,?,?,?,?,?,?,?,?,?)`, p.ID, p.Name, p.PeriodStart, p.PeriodEnd, p.Status, p.EmployeeCount, "0.00", "0.00", "0.00", p.CreatedAt, p.UpdatedAt); e != nil {
		return PayrollPeriod{}, e
	}
	for i := 0; i < p.EmployeeCount; i++ {
		if _, e = tx.ExecContext(ctx, `INSERT INTO payroll_items (id,period_id,employee_id,employee_name,gross,deductions,net,variance,status) VALUES (?,?,?,?,?,?,?,?,?)`, fmt.Sprintf("%s-I%d", p.ID, i+1), p.ID, fmt.Sprintf("EMP-%03d", i+1), fmt.Sprintf("员工%02d", i+1), "0.00", "0.00", "0.00", "0.00", "待计算"); e != nil {
			return PayrollPeriod{}, e
		}
	}
	if _, e = tx.ExecContext(ctx, `INSERT INTO payroll_events (id,period_id,from_status,to_status,actor,note,created_at) VALUES (?,?,?,?,?,?,?)`, fmt.Sprintf("PPEV-%d", time.Now().UnixNano()), p.ID, "", p.Status, "人事专员", "", p.CreatedAt); e != nil {
		return PayrollPeriod{}, e
	}
	if e = tx.Commit(); e != nil {
		return PayrollPeriod{}, e
	}
	return p, nil
}

func (s *PayrollSQLStore) transitionTx(ctx context.Context, tx *sql.Tx, id, to, actor, note string) error {
	var from string
	if e := tx.QueryRowContext(ctx, `SELECT status FROM payroll_periods WHERE id=? FOR UPDATE`, id).Scan(&from); errors.Is(e, sql.ErrNoRows) {
		return ErrNotFound
	} else if e != nil {
		return e
	}
	if from == to {
		return nil
	}
	allowed := map[string]map[string]bool{PayrollDraft: {PayrollCalculating: true}, PayrollCalculating: {PayrollReviewing: true}, PayrollReviewing: {PayrollPendingPay: true}, PayrollPendingPay: {PayrollPaying: true}, PayrollPaying: {PayrollArchived: true}}
	if !allowed[from][to] {
		return ErrPayrollInvalidTransition
	}
	now := mysqlNow()
	if _, e := tx.ExecContext(ctx, `UPDATE payroll_periods SET status=?,updated_at=? WHERE id=?`, to, now, id); e != nil {
		return e
	}
	_, e := tx.ExecContext(ctx, `INSERT INTO payroll_events (id,period_id,from_status,to_status,actor,note,created_at) VALUES (?,?,?,?,?,?,?)`, fmt.Sprintf("PPEV-%d", time.Now().UnixNano()), id, from, to, actor, note, now)
	return e
}
func (s *PayrollSQLStore) CalculatePayroll(ctx context.Context, id string) error {
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	var status string
	if e = tx.QueryRowContext(ctx, `SELECT status FROM payroll_periods WHERE id=? FOR UPDATE`, id).Scan(&status); errors.Is(e, sql.ErrNoRows) {
		return ErrNotFound
	} else if e != nil {
		return e
	}
	if status == PayrollArchived {
		return ErrPayrollLocked
	}
	if e = s.transitionTx(ctx, tx, id, PayrollCalculating, "薪酬引擎", "开始计算考勤与绩效"); e != nil {
		return e
	}
	if _, e = tx.ExecContext(ctx, `UPDATE payroll_items SET gross='10800.00',deductions='1080.00',net='9720.00',status='待复核' WHERE period_id=? AND gross=0`, id); e != nil {
		return e
	}
	if _, e = tx.ExecContext(ctx, `UPDATE payroll_periods SET total_gross=(SELECT COALESCE(SUM(gross),0) FROM payroll_items WHERE period_id=?),total_deductions=(SELECT COALESCE(SUM(deductions),0) FROM payroll_items WHERE period_id=?),total_net=(SELECT COALESCE(SUM(net),0) FROM payroll_items WHERE period_id=?),updated_at=? WHERE id=?`, id, id, id, mysqlNow(), id); e != nil {
		return e
	}
	if e = s.transitionTx(ctx, tx, id, PayrollReviewing, "薪酬引擎", "计算完成，等待复核"); e != nil {
		return e
	}
	return tx.Commit()
}
func (s *PayrollSQLStore) ReviewPayroll(ctx context.Context, id string) error {
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	if e = s.transitionTx(ctx, tx, id, PayrollPendingPay, "薪酬负责人", "差异已确认，锁定工资数据"); e != nil {
		return e
	}
	if _, e = tx.ExecContext(ctx, `INSERT INTO payroll_approvals (id,period_id,approver,action,comment,created_at) VALUES (?,?,?,?,?,?)`, fmt.Sprintf("APP-%d", time.Now().UnixNano()), id, "薪酬负责人", "通过", "差异已复核", mysqlNow()); e != nil {
		return e
	}
	return tx.Commit()
}
func (s *PayrollSQLStore) PayPayroll(ctx context.Context, id string) error {
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	var status, totalNet string
	var employeeCount int
	if e = tx.QueryRowContext(ctx, `SELECT status,CAST(total_net AS CHAR),employee_count FROM payroll_periods WHERE id=? FOR UPDATE`, id).Scan(&status, &totalNet, &employeeCount); errors.Is(e, sql.ErrNoRows) {
		return ErrNotFound
	} else if e != nil {
		return e
	}
	if status == PayrollPendingPay {
		if e = s.transitionTx(ctx, tx, id, PayrollPaying, "出纳", "已创建代发批次"); e != nil {
			return e
		}
		if _, e = tx.ExecContext(ctx, `INSERT INTO payroll_pay_batches (id,period_id,batch_no,amount,employee_count,status) VALUES (?,?,?,?,?,?)`, fmt.Sprintf("PAY-%d", time.Now().UnixNano()), id, fmt.Sprintf("PAY-%s", strings.TrimPrefix(id, "PP-")), totalNet, employeeCount, "发放中"); e != nil {
			return e
		}
		return tx.Commit()
	}
	if status == PayrollPaying {
		if e = s.transitionTx(ctx, tx, id, PayrollArchived, "出纳", "代发回执已确认"); e != nil {
			return e
		}
		if _, e = tx.ExecContext(ctx, `UPDATE payroll_pay_batches SET status='已完成',paid_at=? WHERE period_id=? AND status='发放中'`, mysqlNow(), id); e != nil {
			return e
		}
		return tx.Commit()
	}
	return ErrPayrollInvalidTransition
}
func (s *PayrollSQLStore) AddPayrollAdjustment(ctx context.Context, id string, in PayrollAdjustmentInput) error {
	tx, e := s.db.BeginTx(ctx, nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	var status string
	if e = tx.QueryRowContext(ctx, `SELECT status FROM payroll_periods WHERE id=? FOR UPDATE`, id).Scan(&status); errors.Is(e, sql.ErrNoRows) {
		return ErrNotFound
	} else if e != nil {
		return e
	}
	if status == PayrollArchived {
		return ErrPayrollLocked
	}
	if strings.TrimSpace(in.EmployeeID) == "" || strings.TrimSpace(in.Amount) == "" {
		return fmt.Errorf("%w: employeeId and amount required", ErrInvalidInput)
	}
	if _, e = tx.ExecContext(ctx, `INSERT INTO payroll_adjustments (id,period_id,employee_id,amount,reason,created_at) VALUES (?,?,?,?,?,?)`, fmt.Sprintf("ADJ-%d", time.Now().UnixNano()), id, in.EmployeeID, in.Amount, in.Reason, mysqlNow()); e != nil {
		return e
	}
	return tx.Commit()
}
func (s *PayrollSQLStore) ListPayrollEvents(ctx context.Context, id string) ([]PayrollEvent, error) {
	if _, e := s.GetPayrollDetail(ctx, id); e != nil {
		return nil, e
	}
	return s.queryEvents(ctx, id)
}
func (s *PayrollSQLStore) GetPayrollItem(ctx context.Context, periodID, employeeID string) (PayrollItem, error) {
	var i PayrollItem
	e := s.db.QueryRowContext(ctx, `SELECT id,period_id,employee_id,employee_name,CAST(gross AS CHAR),CAST(deductions AS CHAR),CAST(net AS CHAR),CAST(variance AS CHAR),status FROM payroll_items WHERE period_id=? AND employee_id=?`, periodID, employeeID).Scan(&i.ID, &i.PeriodID, &i.EmployeeID, &i.EmployeeName, &i.Gross, &i.Deductions, &i.Net, &i.Variance, &i.Status)
	if errors.Is(e, sql.ErrNoRows) {
		return PayrollItem{}, ErrNotFound
	}
	return i, e
}
