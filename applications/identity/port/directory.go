// Package port describes the external directory data consumed by identity.
package port

import (
	"context"
	"errors"

	"horizon/internal/repository/dbgen"
)

type Department struct {
	ID       int64
	ParentID int64
	Name     string
}

type Member struct {
	UserID         string  `json:"userid"`
	Name           string  `json:"name"`
	Departments    []int64 `json:"department"`
	MainDepartment int64   `json:"main_department"`
	Status         int     `json:"status"`
}

type Directory interface {
	DepartmentMembers(context.Context, int64) ([]Member, error)
	Key() string
	CorpKey() string
	Departments(context.Context) ([]Department, error)
}

type DirectorySource interface {
	DirectoryForTenant(context.Context, dbgen.DBTX, string) (Directory, error)
}

// A write connection is deliberately separate from the directory import reader.
type MemberWriterSource interface {
	WriterForTenant(context.Context, dbgen.DBTX, string) (MemberWriter, error)
	RemovalForTenant(context.Context, dbgen.DBTX, string) (MemberRemover, error)
}

// The read side uses the visible application directory. The write side must
// have editing rights for the same enterprise.
type MemberRemover interface {
	CorpKey() string
	Lookup(context.Context, string) (Member, bool, error)
	DeleteMember(context.Context, string) error
}

// Only the upstream code and operation are safe to keep with the receipt.
// A token error must not be mistaken for a response about the member.
type MemberDeleteError struct {
	Code         int
	TokenRequest bool
}

func (*MemberDeleteError) Error() string { return "directory: member removal rejected" }

var ErrRemovalUncertain = errors.New("directory: member removal outcome unknown")

type MemberWriter interface {
	Key() string
	CorpKey() string
	Department(context.Context, int64) (Department, error)
	Lookup(context.Context, string) (Member, bool, error)
	CreateMember(context.Context, NewMember) error
}

type NewMember struct {
	UserID, Name, Mobile, Position string
	DepartmentID                   int64
}

var ErrMemberUncertain = errors.New("directory: member creation outcome unknown")
