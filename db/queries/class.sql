-- name: GetStudentCount :one
SELECT COUNT(*) AS student_count
FROM student_class_join sc
JOIN users u ON u.id = sc.student_id
WHERE sc.class_id = $1
  AND u.role = 'student';


-- name: CreateNewClass :one
INSERT INTO classes (
  class_name,
  teacher_id
)
VALUES (
  $1,
  $2
)
RETURNING
  id,
  class_name,
  teacher_id;


-- name: CheckClassByName :one
SELECT EXISTS(
  SELECT 1
  FROM classes
  WHERE class_name = $1
) AS exists;


-- name: GetClassIdByName :one
SELECT id
FROM classes
WHERE class_name = $1
LIMIT 1;

-- name: GetTeacherIdByClassID :one
SELECT teacher_id
FROM classes
WHERE id = $1
LIMIT 1;

-- name: AddStudentToClass :exec
INSERT INTO student_class_join (
  student_id,
  class_id
) VALUES ($1, $2)
ON CONFLICT (student_id, class_id) DO NOTHING;


-- name: GetClassByName :one
SELECT
  id,
  class_name,
  teacher_id,
  created_at,
  updated_at
FROM classes
WHERE class_name = $1;



-- name: GetClassByTeacherID :one
SELECT *
FROM classes
WHERE teacher_id = $1;


-- name: GetClassByStudentID :one
SELECT c.*
FROM classes c
JOIN student_class_join sc
  ON sc.class_id = c.id
WHERE sc.student_id = $1;


-- name: GetStudentsInClass :many
SELECT u.id, u.name, u.email
FROM users u
JOIN student_class_join sc
  ON sc.student_id = u.id
WHERE sc.class_id = $1
  AND u.role = 'student';




-- name: IsStudentInClass :one
SELECT 1
FROM student_class_join
WHERE student_id = $1 AND class_id = $2;

-- name: GetAllStudents :many
SELECT
    id,
    name,
    email
FROM users
WHERE role = 'student';

-- name: GetAttendanceBySessionAndStudent :one
SELECT
  id,
  session_id,
  student_id,
  status,
  created_at
FROM attendance_records
WHERE session_id = $1
  AND student_id = $2;

-- name: CreateAttendanceSession :one
INSERT INTO attendance_sessions (class_id, session_date)
VALUES ($1, $2)
ON CONFLICT (class_id, session_date)
DO UPDATE SET class_id = EXCLUDED.class_id
RETURNING *;

-- name: UpsertAttendanceRecord :exec
INSERT INTO attendance_records (session_id, student_id, status)
VALUES ($1, $2, $3)
ON CONFLICT (session_id, student_id)
DO UPDATE SET status = EXCLUDED.status, created_at = now();
