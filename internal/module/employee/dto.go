package employee

type CreateEmployeeRequest struct {
	Name     string `json:"name" binding:"required"`
	Email    string `json:"email" binding:"required,email"`
	Password string `json:"password" binding:"required"`
}

type EmployeeResponse struct {
	ID       int64  `json:"id"`
	Nik      string `json:"nik,omitempty"`
	FullName string `json:"full_name"`
	Email    string `json:"email"`
	UserType string `json:"user_type"`
}

func toEmployeeResponse(e *Employee) EmployeeResponse {
	return EmployeeResponse{
		ID:       e.ID,
		Nik:      e.Nik,
		FullName: e.FullName,
		Email:    e.Email,
		UserType: e.UserType,
	}
}
