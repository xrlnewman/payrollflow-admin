package main

import (
	"database/sql"
	"testing"
)

func TestSelectPayrollStoreUsesSQLWhenConfigured(t *testing.T) {
	if _, ok := selectPayrollStore(&SQLStore{db: &sql.DB{}}).(*PayrollSQLStore); !ok {
		t.Fatal("SQLStore must select PayrollSQLStore")
	}
}

func TestSelectPayrollStoreKeepsMemoryForDemo(t *testing.T) {
	if _, ok := selectPayrollStore(NewMemoryStore()).(*PayrollMemoryStore); !ok {
		t.Fatal("memory CareStore must select PayrollMemoryStore")
	}
}
