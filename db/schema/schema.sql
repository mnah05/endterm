-- Enable UUID generation
create extension IF not exists "pgcrypto";

-- =====================
-- USER & ROLE
-- =====================
create type user_role as ENUM('teacher', 'student');

create table users (
  id UUID primary key default gen_random_uuid (),
  name TEXT not null,
  email TEXT not null,
  password TEXT not null,
  role user_role not null,
  created_at TIMESTAMPTZ not null default now(),
  updated_at TIMESTAMPTZ not null default now()
);

create unique INDEX users_email_lower_idx on users (LOWER(email));

-- =====================
-- CLASSES
-- =====================
create table classes (
  id UUID primary key default gen_random_uuid (),
  class_name TEXT not null unique,
  teacher_id UUID not null,
  created_at TIMESTAMPTZ not null default now(),
  updated_at TIMESTAMPTZ not null default now(),
  constraint fk_classes_teacher foreign KEY (teacher_id) references users (id) on delete CASCADE
);

create index idx_classes_teacher_id on classes (teacher_id);

-- =====================
-- STUDENT ↔ CLASS JOIN
-- =====================
create table student_class_join (
  student_id UUID not null,
  class_id UUID not null,
  created_at TIMESTAMPTZ not null default now(),
  updated_at TIMESTAMPTZ not null default now(),
  constraint pk_student_class primary key (student_id, class_id),
  constraint fk_sc_student foreign KEY (student_id) references users (id) on delete CASCADE,
  constraint fk_sc_class foreign KEY (class_id) references classes (id) on delete CASCADE
);

-- =====================
-- ATTENDANCE
-- =====================
create type attendance_status as ENUM('present', 'absent');

-- Session per class per day
create table attendance_sessions (
  id UUID primary key default gen_random_uuid (),
  class_id UUID not null,
  session_date DATE not null default CURRENT_DATE,
  created_at TIMESTAMPTZ not null default now(),
  constraint fk_as_class foreign KEY (class_id) references classes (id) on delete CASCADE,
  constraint uq_class_session_date unique (class_id, session_date)
);

-- Attendance per student per session
create table attendance_records (
  id BIGSERIAL primary key,
  session_id UUID not null,
  student_id UUID not null,
  status attendance_status not null,
  created_at TIMESTAMPTZ not null default now(),
  constraint fk_ar_session foreign KEY (session_id) references attendance_sessions (id) on delete CASCADE,
  constraint fk_ar_student foreign KEY (student_id) references users (id) on delete CASCADE,
  constraint uq_student_session unique (session_id, student_id)
);
