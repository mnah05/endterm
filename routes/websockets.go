package routes

import (
	"context"
	"encoding/json"
	"end/database"
	"end/util"
	"net/http"
	"sync"
	"time"

	"github.com/go-playground/validator/v10"
	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	"github.com/labstack/echo/v4"
)

type ATTENDANCE struct {
	StudentID string `json:"student_id" validate:"required,uuid"`
	Status    bool   `json:"status"`
}

type ActiveSession struct {
	TeacherID     uuid.UUID    `json:"teacher_id"`
	ClassID       string       `json:"class_id"`
	StartedAt     string       `json:"started_at"`
	Attendance    []ATTENDANCE `json:"attendance"`
	TotalStudents int64        `json:"total_students"`
	PresentCount  int          `json:"present_count"`
	AbsentCount   int          `json:"absent_count"`
	UnmarkedCount int          `json:"unmarked_count"`
}

type ClassId struct {
	ClassId string `json:"class_id" validate:"required,uuid"`
}

type WSClient struct {
	Conn   *websocket.Conn
	UserID uuid.UUID
	Role   string
	Send   chan []byte
}

type WSMessage struct {
	Event string          `json:"event"`
	Data  json.RawMessage `json:"data"`
}

var (
	activeSession *ActiveSession
	clients       = make(map[*websocket.Conn]*WSClient)
	mu            sync.Mutex
)

var upgrader = websocket.Upgrader{
	CheckOrigin: func(r *http.Request) bool {
		return true
	},
}

func wsWriter(client *WSClient) {
	for msg := range client.Send {
		_ = client.Conn.WriteMessage(websocket.TextMessage, msg)
	}
}

func calculateAttendanceStats(session *ActiveSession) {
	presentCount := 0
	absentCount := 0

	for _, att := range session.Attendance {
		if att.Status {
			presentCount++
		} else {
			absentCount++
		}
	}

	session.PresentCount = presentCount
	session.AbsentCount = absentCount
	session.UnmarkedCount = int(session.TotalStudents) - (presentCount + absentCount)
}

func saveAttendanceToDB(
	ctx context.Context,
	q *database.Queries,
	classID uuid.UUID,
	attendance []ATTENDANCE,
) error {
	// Create today's session date
	today := time.Now().UTC()
	sessionDate := time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, time.UTC)

	// Create or get today's session
	session, err := q.CreateAttendanceSession(ctx, database.CreateAttendanceSessionParams{
		ClassID:     classID,
		SessionDate: sessionDate,
	})
	if err != nil {
		return err
	}

	// Insert each attendance record
	for _, att := range attendance {
		studentID, err := uuid.Parse(att.StudentID)
		if err != nil {
			return err
		}

		var status database.AttendanceStatus
		if att.Status {
			status = database.AttendanceStatusPresent
		} else {
			status = database.AttendanceStatusAbsent
		}

		err = q.UpsertAttendanceRecord(ctx, database.UpsertAttendanceRecordParams{
			SessionID: session.ID,
			StudentID: studentID,
			Status:    status,
		})
		if err != nil {
			return err
		}
	}

	return nil
}

func SetupWebSocketRoutes(
	e *echo.Echo,
	q *database.Queries,
	jwtSecret []byte,
	v *validator.Validate,
) {

	// START ATTENDANCE SESSION (HTTP)
	e.POST("/attendance/start", func(c echo.Context) error {
		claims := getClaims(c)

		var req ClassId
		if err := c.Bind(&req); err != nil {
			return util.BadRequest(c, "class_id required")
		}
		if err := v.Struct(req); err != nil {
			return util.BadRequest(c, err.Error())
		}

		classUUID, err := uuid.Parse(req.ClassId)
		if err != nil {
			return util.BadRequest(c, "invalid class_id")
		}

		ctx := c.Request().Context()
		teacherID, err := q.GetTeacherIdByClassID(ctx, classUUID)
		if err != nil {
			return util.BadRequest(c, err.Error())
		}

		if teacherID != claims.UserID {
			return util.Unauthorized(c, "not class teacher")
		}

		// Get total student count
		totalStudentCount, err := q.GetStudentCount(ctx, classUUID)
		if err != nil {
			return util.BadRequest(c, err.Error())
		}

		mu.Lock()
		defer mu.Unlock()

		if activeSession != nil {
			return util.BadRequest(c, "session already active")
		}

		activeSession = &ActiveSession{
			TeacherID:     claims.UserID,
			ClassID:       req.ClassId,
			StartedAt:     time.Now().UTC().Format(time.RFC3339),
			Attendance:    []ATTENDANCE{},
			TotalStudents: totalStudentCount,
			PresentCount:  0,
			AbsentCount:   0,
			UnmarkedCount: int(totalStudentCount),
		}

		return c.JSON(http.StatusOK, echo.Map{
			"success": true,
			"data":    activeSession,
		})
	}, authUserMiddleware(jwtSecret))

	e.GET("/ws", func(c echo.Context) error {
		claims := getClaims(c)

		if claims.Role != "teacher" && claims.Role != "student" {
			return util.Unauthorized(c, "not allowed")
		}

		mu.Lock()
		if activeSession == nil {
			mu.Unlock()
			return util.BadRequest(c, "no active session")
		}

		if claims.Role == "teacher" &&
			activeSession.TeacherID != claims.UserID {
			mu.Unlock()
			return util.Unauthorized(c, "not session owner")
		}
		mu.Unlock()

		conn, err := upgrader.Upgrade(c.Response(), c.Request(), nil)
		if err != nil {
			return util.InternalError(c, err.Error())
		}

		client := &WSClient{
			Conn:   conn,
			UserID: claims.UserID,
			Role:   claims.Role,
			Send:   make(chan []byte, 256),
		}

		mu.Lock()
		clients[conn] = client
		mu.Unlock()

		go wsWriter(client)

		defer func() {
			mu.Lock()
			delete(clients, conn)
			mu.Unlock()
			close(client.Send)
			conn.Close()
		}()

		conn.SetReadLimit(10 * 1024)

		// READ LOOP
		for {
			msgType, msg, err := conn.ReadMessage()
			if err != nil {
				break
			}

			if msgType != websocket.TextMessage {
				continue
			}

			var wsMsg WSMessage
			if err := json.Unmarshal(msg, &wsMsg); err != nil {
				continue
			}

			switch wsMsg.Event {

			case "ATTENDANCE":
				if client.Role != "teacher" {
					continue
				}

				var data ATTENDANCE
				if err := json.Unmarshal(wsMsg.Data, &data); err != nil {
					continue
				}

				if err := v.Struct(data); err != nil {
					continue
				}

				handleAttendance(client, data)

			case "TODAY_SUMMARY":
				if client.Role != "teacher" {
					continue
				}
				handleSummaryRequest(client)

			case "MY_ATTENDANCE":
				if client.Role != "student" {
					continue
				}
				handleMyAttendance(client)

			case "DONE":
				if client.Role != "teacher" {
					continue
				}
				handleDone(c.Request().Context(), client, q)

			case "ping":
				client.Send <- []byte(`{"event":"pong"}`)

			default:
				// ignore unknown events
			}
		}

		return nil
	}, authUserMiddleware(jwtSecret))
}

// --- Handler Functions ---

func handleAttendance(
	_ *WSClient,
	data ATTENDANCE,
) {
	var targets []*WSClient

	mu.Lock()
	if activeSession == nil {
		mu.Unlock()
		return
	}

	activeSession.Attendance = append(activeSession.Attendance, data)
	calculateAttendanceStats(activeSession)

	resp, _ := json.Marshal(echo.Map{
		"event": "ATTENDANCE_MARKED",
		"data":  data,
	})

	for _, c := range clients {
		targets = append(targets, c)
	}
	mu.Unlock()

	//sending to every student
	for _, c := range targets {
		select {
		case c.Send <- resp:
			// sent successfully
		default:
			// client too slow → disconnect
			go disconnectClient(c)
		}
	}
}

func disconnectClient(c *WSClient) {
	mu.Lock()
	_, exists := clients[c.Conn]
	if !exists {
		mu.Unlock()
		return
	}
	delete(clients, c.Conn)
	mu.Unlock()

	close(c.Send)
	_ = c.Conn.Close()
}

func handleSummaryRequest(client *WSClient) {
	var targets []*WSClient

	mu.Lock()
	if activeSession == nil {
		mu.Unlock()
		resp, _ := json.Marshal(echo.Map{
			"event": "ERROR",
			"data":  echo.Map{"message": "no active session"},
		})
		client.Send <- resp
		return
	}

	resp, _ := json.Marshal(echo.Map{
		"event": "TODAY_SUMMARY",
		"data": echo.Map{
			"total_students": activeSession.TotalStudents,
			"present_count":  activeSession.PresentCount,
			"absent_count":   activeSession.AbsentCount,
			"unmarked_count": activeSession.UnmarkedCount,
		},
	})

	for _, c := range clients {
		targets = append(targets, c)
	}
	mu.Unlock()

	// Send to all clients
	for _, c := range targets {
		select {
		case c.Send <- resp:
			// sent successfully
		default:
			// client too slow → disconnect
			go disconnectClient(c)
		}
	}
}

func handleMyAttendance(client *WSClient) {
	mu.Lock()
	defer mu.Unlock()

	if activeSession == nil {
		resp, _ := json.Marshal(echo.Map{
			"event": "ERROR",
			"data":  echo.Map{"message": "no active session"},
		})
		client.Send <- resp
		return
	}

	studentIdStr := client.UserID.String()
	status := "not yet updated"

	//checking for attendace
	for _, att := range activeSession.Attendance {
		if att.StudentID == studentIdStr {
			if att.Status {
				status = "present"
			} else {
				status = "absent"
			}
			break
		}
	}

	resp, _ := json.Marshal(echo.Map{
		"event": "MY_ATTENDANCE",
		"data": echo.Map{
			"status": status,
		},
	})

	client.Send <- resp
}

func handleDone(ctx context.Context, client *WSClient, q *database.Queries) {
	var targets []*WSClient

	mu.Lock()
	if activeSession == nil {
		mu.Unlock()
		resp, _ := json.Marshal(echo.Map{
			"event": "ERROR",
			"data":  echo.Map{"message": "no active session"},
		})
		client.Send <- resp
		return
	}

	// Check if teacher owns the session
	if activeSession.TeacherID != client.UserID {
		mu.Unlock()
		resp, _ := json.Marshal(echo.Map{
			"event": "ERROR",
			"data":  echo.Map{"message": "not session owner"},
		})
		client.Send <- resp
		return
	}

	// Copy session data before clearing
	classID, _ := uuid.Parse(activeSession.ClassID)
	attendanceCopy := make([]ATTENDANCE, len(activeSession.Attendance))
	copy(attendanceCopy, activeSession.Attendance)

	// Clear active session
	activeSession = nil

	for _, c := range clients {
		targets = append(targets, c)
	}
	mu.Unlock()

	// Save to database
	err := saveAttendanceToDB(ctx, q, classID, attendanceCopy)

	var resp []byte
	if err != nil {
		resp, _ = json.Marshal(echo.Map{
			"event": "ERROR",
			"data":  echo.Map{"message": "failed to save attendance: " + err.Error()},
		})
	} else {
		resp, _ = json.Marshal(echo.Map{
			"event": "DONE",
			"data": echo.Map{
				"message": "attendance saved successfully",
			},
		})
	}

	// Notify all clients
	for _, c := range targets {
		select {
		case c.Send <- resp:
		default:
			go disconnectClient(c)
		}
	}
}
