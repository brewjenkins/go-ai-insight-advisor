package employee

import (
	"context"
	"strings"
	"testing"

	"brewjenkins/go-ai-insight-advisor/internal/password"
)

type repoStub struct {
	created      *Employee
	username     string
	passwordHash string
}

func (r *repoStub) Create(_ context.Context, emp *Employee, username, passwordHash string) error {
	r.created = emp
	r.username = username
	r.passwordHash = passwordHash
	return nil
}

func (r *repoStub) FindByID(context.Context, int64) (*Employee, error) {
	return nil, ErrNotFound
}

func (r *repoStub) FindByEmail(context.Context, string) (*Employee, error) {
	return nil, ErrNotFound
}

func TestCreateEmployeeGeneratesUsernameAndHashesPassword(t *testing.T) {
	repo := &repoStub{}
	svc := NewService(repo)

	emp, err := svc.CreateEmployee(context.Background(), CreateEmployeeRequest{
		Name:     "Budi Santoso",
		Email:    "budi@example.com",
		Password: "secret",
	})
	if err != nil {
		t.Fatalf("CreateEmployee failed: %v", err)
	}

	if emp.FullName != "Budi Santoso" || emp.Email != "budi@example.com" {
		t.Fatalf("unexpected employee fields: %+v", emp)
	}
	if !strings.HasPrefix(repo.username, "budi.santoso.") {
		t.Fatalf("generated username = %q, want prefix %q", repo.username, "budi.santoso.")
	}
	if !password.Verify(repo.passwordHash, "secret") {
		t.Fatal("stored password hash does not verify input password")
	}
}
