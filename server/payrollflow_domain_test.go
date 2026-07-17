package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestPayrollPeriodLifecycleUsesDecimalStringsAndEvents(t *testing.T) {
	store := NewPayrollMemoryStore()
	svc := NewPayrollService(store, newMemoryIdempotency())
	ctx := context.Background()
	p, err := svc.CreatePayrollPeriod(ctx, CreatePayrollPeriodInput{Name: "2026年7月薪资", PeriodStart: "2026-07-01", PeriodEnd: "2026-07-31", EmployeeCount: 2}, "pp-1")
	if err != nil { t.Fatal(err) }
	if p.Status != PayrollDraft { t.Fatalf("status = %q", p.Status) }
	if _, err = svc.CalculatePayroll(ctx, p.ID, "calc-1"); err != nil { t.Fatal(err) }
	if _, err = svc.ReviewPayroll(ctx, p.ID, "review-1"); err != nil { t.Fatal(err) }
	if _, err = svc.AddPayrollAdjustment(ctx, p.ID, PayrollAdjustmentInput{EmployeeID: "EMP-001", Amount: "120.35", Reason: "夜班补贴"}, "adj-1"); err != nil { t.Fatal(err) }
	if _, err = svc.PayPayroll(ctx, p.ID, "pay-1"); err != nil { t.Fatal(err) }
	final, err := svc.PayPayroll(ctx, p.ID, "pay-2")
	if err != nil { t.Fatal(err) }
	if final.Status != PayrollArchived { t.Fatalf("final status = %q", final.Status) }
	if _, err := svc.AddPayrollAdjustment(ctx, p.ID, PayrollAdjustmentInput{EmployeeID: "EMP-001", Amount: "1.00"}, "late"); !errors.Is(err, ErrPayrollLocked) { t.Fatalf("expected locked error, got %v", err) }
	events, err := store.ListPayrollEvents(ctx, p.ID)
	if err != nil || len(events) < 5 { t.Fatalf("events=%d err=%v", len(events), err) }
	item, err := store.GetPayrollItem(ctx, p.ID, "EMP-001")
	if err != nil { t.Fatal(err) }
	if item.Net == "" || item.Gross == "" { t.Fatalf("decimal fields missing: %+v", item) }
}

func TestPayrollRouterEnvelopeAndPeriodFilter(t *testing.T) {
	r := NewRouter(NewMemoryStore(), newMemoryIdempotency())
	body := bytes.NewBufferString(`{"name":"2026年8月薪资","periodStart":"2026-08-01","periodEnd":"2026-08-31","employeeCount":2}`)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/payroll-periods", body)
	req.Header.Set("Content-Type", "application/json"); req.Header.Set("Idempotency-Key", "router-payroll")
	res := httptest.NewRecorder(); r.ServeHTTP(res, req)
	if res.Code != http.StatusCreated { t.Fatalf("status=%d body=%s", res.Code, res.Body.String()) }
	var envelope struct { Code int `json:"code"`; Data PayrollPeriod `json:"data"` }
	if err := json.Unmarshal(res.Body.Bytes(), &envelope); err != nil { t.Fatal(err) }
	if envelope.Code != 0 || envelope.Data.ID == "" { t.Fatalf("bad envelope: %+v", envelope) }
	list := httptest.NewRecorder(); r.ServeHTTP(list, httptest.NewRequest(http.MethodGet, "/api/v1/payroll-periods?keyword=2026年8月&pageSize=10", nil))
	if list.Code != http.StatusOK || !bytes.Contains(list.Body.Bytes(), []byte("2026年8月")) { t.Fatalf("list=%d body=%s", list.Code, list.Body.String()) }
}
