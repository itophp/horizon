// Package port contains minimal projections consumed by attendance.
package port

import (
	"context"

	"horizon/internal/repository/dbgen"
)

type Person struct {
	ID, AccountID, DepartmentID  int64
	EmployeeNo, Start, End, Name string
}

type Posting struct {
	EmployeeID, AccountID, DepartmentID, JobID, PayVersion, Revision int64
	Date, EmployeeNo, Name, Department, Job, PayType, Source         string
}

type People interface {
	LinkedEmployee(ctx context.Context, db dbgen.DBTX, tenant string, org, account int64) (int64, error)
	List(ctx context.Context, db dbgen.DBTX, tenant string, org int64, from, until string) ([]Person, error)
	Days(ctx context.Context, db dbgen.DBTX, tenant string, org int64, from, until string, accountID, employeeID int64) ([]Posting, error)
}
