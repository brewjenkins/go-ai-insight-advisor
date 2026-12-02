package authentication

import (
	"context"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
)

const contextEmployeeIDKey = "employee_id"

type AccessValidator interface {
	ValidateAccess(ctx context.Context, employeeID int64, accessToken string) (bool, error)
}

func AuthMiddleware(secret string, sessions AccessValidator) gin.HandlerFunc {
	return func(c *gin.Context) {
		parts := strings.Fields(c.GetHeader("Authorization"))
		if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
			return
		}
		employeeID, err := parseAccessToken(parts[1], secret)
		if err != nil || sessions == nil {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
			return
		}
		ok, err := sessions.ValidateAccess(c.Request.Context(), employeeID, parts[1])
		if err != nil || !ok {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "unauthorized"})
			return
		}
		c.Set(contextEmployeeIDKey, employeeID)
		c.Next()
	}
}

func EmployeeIDFromContext(c *gin.Context) (int64, bool) {
	id, ok := c.Get(contextEmployeeIDKey)
	if !ok {
		return 0, false
	}
	employeeID, ok := id.(int64)
	return employeeID, ok
}
