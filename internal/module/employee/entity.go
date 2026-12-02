package employee

import (
	"errors"
	"time"
)

var (
	ErrNotFound   = errors.New("employee not found")
	ErrEmailTaken = errors.New("email already exists")
)

type Employee struct {
	ID        int64     `db:"id" json:"id"`
	Nik       string    `db:"nik" json:"nik"`
	FullName  string    `db:"full_name" json:"full_name"`
	Email     string    `db:"email" json:"email"`
	UserType  string    `db:"user_type" json:"user_type"`
	CreatedBy int64     `db:"created_by" json:"created_by"`
	UpdatedBy int64     `db:"updated_by" json:"updated_by"`
	CreatedAt time.Time `db:"created_at" json:"created_at"`
	UpdatedAt time.Time `db:"updated_at" json:"updated_at"`
}
