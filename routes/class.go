package routes

import (
	"database/sql"
	"end/database"
	"end/util"
	"log"
	"net/http"
	"strings"

	"github.com/go-playground/validator/v10"
	"github.com/google/uuid"
	"github.com/labstack/echo/v4"
)

type CreateClassRequest struct {
	ClassName string `json:"classname" validate:"required,min=1,max=255"`
}

type StudentId struct {
	StID string `json:"student_id" validate:"required,uuid"`
}

type StudentResponse struct {
	ID    uuid.UUID `json:"_id"`
	Name  string    `json:"name"`
	Email string    `json:"email"`
}

type ClassResponse struct {
	ID        uuid.UUID         `json:"_id"`
	ClassName string            `json:"className"`
	TeacherID uuid.UUID         `json:"teacherId"`
	Students  []StudentResponse `json:"students"`
}

// ================= AUTH (STUDENT OR TEACHER) =================
func authUserMiddleware(jwtSecret []byte) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			authHeader := c.Request().Header.Get("Authorization")
			if authHeader == "" {
				return util.SendError(c, http.StatusUnauthorized, "authorization header missing")
			}

			const prefix = "Bearer "
			if !strings.HasPrefix(authHeader, prefix) {
				return util.SendError(c, http.StatusUnauthorized, "invalid authorization format")
			}

			tokenString := strings.TrimPrefix(authHeader, prefix)

			claims, err := util.VerifyJWT(tokenString, jwtSecret)
			if err != nil {
				return util.SendError(c, http.StatusUnauthorized, "invalid or expired token")
			}

			if claims.Role != "student" && claims.Role != "teacher" {
				return util.SendError(c, http.StatusForbidden, "not authorized")
			}

			c.Set("claims", claims)
			return next(c)
		}
	}
}

// ================= CLAIMS HELPER =================
func getClaims(c echo.Context) *util.Claims {
	claims, ok := c.Get("claims").(*util.Claims)
	if !ok {
		return nil
	}
	return claims
}

// ================= ROUTES =================
func ClassRegister(e *echo.Echo, q *database.Queries, v *validator.Validate, jwtSecret []byte) {

	// ================= CREATE CLASS (TEACHER ONLY) =================
	e.POST("/class", func(c echo.Context) error {
		claims := getClaims(c)

		if claims.Role != "teacher" {
			return util.SendError(c, http.StatusForbidden, "only teachers can create classes")
		}

		var req CreateClassRequest
		if err := c.Bind(&req); err != nil {
			return util.BadRequest(c, "invalid request body")
		}
		if err := v.Struct(req); err != nil {
			return util.BadRequest(c, err.Error())
		}

		ctx := c.Request().Context()
		className := strings.ToLower(strings.TrimSpace(req.ClassName))

		exists, err := q.CheckClassByName(ctx, className)
		if err != nil {
			log.Printf("check class error: %v", err)
			return util.InternalError(c, "failed to check class")
		}
		if exists {
			return util.BadRequest(c, "class already exists")
		}

		class, err := q.CreateNewClass(ctx, database.CreateNewClassParams{
			ClassName: className,
			TeacherID: claims.UserID,
		})
		if err != nil {
			log.Printf("create class error: %v", err)
			return util.InternalError(c, "failed to create class")
		}

		return util.Created(c, class)
	}, authUserMiddleware(jwtSecret))

	// ================= ADD STUDENT (TEACHER ONLY) =================
	e.POST("/class/:classname/add-student", func(c echo.Context) error {
		claims := getClaims(c)

		if claims.Role != "teacher" {
			return util.SendError(c, http.StatusForbidden, "only teachers can add students")
		}

		className := strings.ToLower(strings.TrimSpace(c.Param("classname")))
		ctx := c.Request().Context()

		class, err := q.GetClassByName(ctx, className)
		if err != nil {
			if err == sql.ErrNoRows {
				return util.BadRequest(c, "class not found")
			}
			return util.InternalError(c, "failed to fetch class")
		}

		if class.TeacherID != claims.UserID {
			return util.SendError(c, http.StatusForbidden, "not your class")
		}

		var req StudentId
		if err := c.Bind(&req); err != nil {
			return util.BadRequest(c, "invalid request body")
		}
		if err := v.Struct(req); err != nil {
			return util.BadRequest(c, err.Error())
		}

		studentID := uuid.MustParse(req.StID)

		user, err := q.GetUserByID(ctx, studentID)
		if err != nil || user.Role != "student" {
			return util.BadRequest(c, "invalid student")
		}

		if err := q.AddStudentToClass(ctx, database.AddStudentToClassParams{
			StudentID: studentID,
			ClassID:   class.ID,
		}); err != nil {
			return util.InternalError(c, "failed to add student")
		}

		return util.Created(c, echo.Map{
			"classname":  className,
			"class_id":   class.ID,
			"student_id": studentID,
		})
	}, authUserMiddleware(jwtSecret))

	// ================= GET ALL STUDENTS (TEACHER ONLY) =================
	e.GET("/student", func(c echo.Context) error {
		claims := getClaims(c)

		if claims.Role != "teacher" {
			return util.Forbidden(c, "only teachers are allowed")
		}
		ctx := c.Request().Context()

		students, err := q.GetAllStudents(ctx)
		if err != nil {
			return util.InternalError(c, "Failed to fetch students")
		}

		respST := make([]StudentResponse, 0, len(students))
		for _, s := range students {
			respST = append(respST, StudentResponse{
				ID:    s.ID,
				Name:  s.Name,
				Email: s.Email,
			})
		}

		return c.JSON(http.StatusOK, echo.Map{
			"success": true,
			"data": echo.Map{
				"students": respST,
			},
		})
	}, authUserMiddleware(jwtSecret))

	// ================= GET ATTENDANCE STATUS (STUDENT ONLY) =================
	// IMPORTANT: This route must come BEFORE /class/:classname to avoid conflicts
	e.GET("/class/:sessionid/status", func(c echo.Context) error {
		claims := getClaims(c)
		if claims == nil {
			return util.SendError(c, http.StatusUnauthorized, "unauthorized")
		}

		if claims.Role != "student" {
			return util.SendError(c, http.StatusForbidden, "only students are allowed")
		}

		sessionIDStr := c.Param("sessionid")
		sessionID, err := uuid.Parse(sessionIDStr)
		if err != nil {
			return util.BadRequest(c, "invalid session ID format")
		}

		studentID := claims.UserID
		ctx := c.Request().Context()

		attendance, err := q.GetAttendanceBySessionAndStudent(ctx, database.GetAttendanceBySessionAndStudentParams{
			SessionID: sessionID,
			StudentID: studentID,
		})

		if err != nil {
			if err == sql.ErrNoRows {
				return c.JSON(http.StatusOK, echo.Map{
					"success": true,
					"data": echo.Map{
						"classId": sessionID.String(),
						"status":  nil,
					},
				})
			}
			log.Printf("get attendance error: %v", err)
			return util.InternalError(c, "failed to fetch attendance")
		}

		return c.JSON(http.StatusOK, echo.Map{
			"success": true,
			"data": echo.Map{
				"classId": sessionID.String(),
				"status":  attendance.Status,
			},
		})
	}, authUserMiddleware(jwtSecret))

	// ================= GET CLASS (STUDENT OR TEACHER) =================
	e.GET("/class/:classname", func(c echo.Context) error {
		claims := getClaims(c)
		if claims == nil {
			return util.SendError(c, http.StatusUnauthorized, "unauthorized")
		}

		className := strings.ToLower(strings.TrimSpace(c.Param("classname")))
		ctx := c.Request().Context()

		class, err := q.GetClassByName(ctx, className)
		if err != nil {
			if err == sql.ErrNoRows {
				return util.SendError(c, http.StatusNotFound, "class not found")
			}
			return util.InternalError(c, "failed to fetch class")
		}

		switch claims.Role {
		case "teacher":
			if class.TeacherID != claims.UserID {
				return util.SendError(c, http.StatusForbidden, "not your class")
			}

		case "student":
			_, err := q.IsStudentInClass(ctx, database.IsStudentInClassParams{
				StudentID: claims.UserID,
				ClassID:   class.ID,
			})
			if err != nil {
				return util.SendError(c, http.StatusForbidden, "not enrolled in class")
			}

		default:
			return util.SendError(c, http.StatusForbidden, "not authorized")
		}

		students, err := q.GetStudentsInClass(ctx, class.ID)
		if err != nil {
			return util.InternalError(c, "failed to fetch students")
		}

		respStudents := make([]StudentResponse, 0, len(students))
		for _, s := range students {
			respStudents = append(respStudents, StudentResponse{
				ID:    s.ID,
				Name:  s.Name,
				Email: s.Email,
			})
		}

		return c.JSON(http.StatusOK, echo.Map{
			"success": true,
			"data": ClassResponse{
				ID:        class.ID,
				ClassName: className,
				TeacherID: class.TeacherID,
				Students:  respStudents,
			},
		})
	}, authUserMiddleware(jwtSecret))

}
