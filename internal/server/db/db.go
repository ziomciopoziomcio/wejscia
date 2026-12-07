package db

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"wejscia/internal/models"
	"wejscia/internal/rules"
)

type Store struct {
	DB *sql.DB
}

func Open(dbPath string) (*Store, error) {
	if dir := filepath.Dir(dbPath); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return nil, fmt.Errorf("create db dir: %w", err)
		}
	}

	sqlDB, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	sqlDB.SetMaxOpenConns(1)

	for _, pragma := range []string{
		"PRAGMA journal_mode=WAL;",
		"PRAGMA foreign_keys=ON;",
		"PRAGMA busy_timeout=5000;",
	} {
		if _, err := sqlDB.Exec(pragma); err != nil {
			_ = sqlDB.Close()
			return nil, fmt.Errorf("exec %s: %w", pragma, err)
		}
	}

	s := &Store{DB: sqlDB}
	if err := s.migrate(); err != nil {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("migrate: %w", err)
	}
	if err := s.seedDefaults(); err != nil {
		_ = sqlDB.Close()
		return nil, fmt.Errorf("seed: %w", err)
	}
	return s, nil
}

func (s *Store) Close() error {
	return s.DB.Close()
}

func (s *Store) migrate() error {
	schema := `
CREATE TABLE IF NOT EXISTS classes (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	name TEXT NOT NULL UNIQUE,
	description TEXT NOT NULL DEFAULT '',
	created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS known_users (
	sub TEXT PRIMARY KEY,
	email TEXT NOT NULL DEFAULT '',
	name TEXT NOT NULL DEFAULT '',
	roles TEXT NOT NULL DEFAULT '',
	last_login DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS class_managers (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	class_id INTEGER NOT NULL REFERENCES classes(id) ON DELETE CASCADE,
	user_sub TEXT NOT NULL DEFAULT '',
	user_email TEXT NOT NULL DEFAULT '',
	user_name TEXT NOT NULL DEFAULT '',
	UNIQUE(class_id, user_sub, user_email)
);

CREATE TABLE IF NOT EXISTS students (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	class_id INTEGER NOT NULL REFERENCES classes(id) ON DELETE CASCADE,
	first_name TEXT NOT NULL,
	last_name TEXT NOT NULL,
	email TEXT NOT NULL DEFAULT '',
	qr_token TEXT NOT NULL UNIQUE,
	qr_active INTEGER NOT NULL DEFAULT 1,
	custom_rules_json TEXT NOT NULL DEFAULT '[]',
	created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS parents (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	student_id INTEGER NOT NULL REFERENCES students(id) ON DELETE CASCADE,
	first_name TEXT NOT NULL,
	last_name TEXT NOT NULL,
	relation TEXT NOT NULL DEFAULT 'Rodzic',
	email TEXT NOT NULL DEFAULT '',
	qr_token TEXT NOT NULL UNIQUE,
	qr_active INTEGER NOT NULL DEFAULT 1,
	custom_rules_json TEXT NOT NULL DEFAULT '[]',
	created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS guest_passes (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	label TEXT NOT NULL,
	guest_name TEXT NOT NULL,
	qr_token TEXT NOT NULL UNIQUE,
	valid_from DATETIME NOT NULL,
	valid_until DATETIME NOT NULL,
	allowed_hours_json TEXT NOT NULL DEFAULT '[]',
	active INTEGER NOT NULL DEFAULT 1,
	created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS access_rules (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	scope TEXT NOT NULL,
	target_group TEXT NOT NULL DEFAULT '',
	class_id INTEGER NOT NULL DEFAULT 0,
	person_type TEXT NOT NULL DEFAULT '',
	person_id INTEGER NOT NULL DEFAULT 0,
	days_of_week TEXT NOT NULL DEFAULT '1,2,3,4,5',
	start_time TEXT NOT NULL,
	end_time TEXT NOT NULL,
	direction TEXT NOT NULL DEFAULT 'BOTH',
	active INTEGER NOT NULL DEFAULT 1
);

CREATE TABLE IF NOT EXISTS terminals (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	name TEXT NOT NULL DEFAULT '',
	location TEXT NOT NULL DEFAULT '',
	pairing_code TEXT NOT NULL DEFAULT '',
	api_token TEXT NOT NULL DEFAULT '',
	default_direction TEXT NOT NULL DEFAULT 'AUTO',
	last_sync_at DATETIME,
	is_online INTEGER NOT NULL DEFAULT 0,
	pending_count INTEGER NOT NULL DEFAULT 0,
	created_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS access_logs (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	event_uuid TEXT NOT NULL UNIQUE,
	terminal_id INTEGER NOT NULL DEFAULT 0,
	person_type TEXT NOT NULL,
	person_id INTEGER NOT NULL DEFAULT 0,
	person_name TEXT NOT NULL,
	class_name TEXT NOT NULL DEFAULT '',
	direction TEXT NOT NULL,
	status TEXT NOT NULL,
	deny_reason TEXT NOT NULL DEFAULT '',
	scanned_at DATETIME NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_students_class ON students(class_id);
CREATE INDEX IF NOT EXISTS idx_parents_student ON parents(student_id);
CREATE INDEX IF NOT EXISTS idx_logs_scanned_at ON access_logs(scanned_at DESC);
CREATE INDEX IF NOT EXISTS idx_logs_person ON access_logs(person_type, person_id);
`
	_, err := s.DB.Exec(schema)
	return err
}

func (s *Store) seedDefaults() error {
	var count int
	if err := s.DB.QueryRow(`SELECT COUNT(*) FROM access_rules WHERE scope = 'GLOBAL'`).Scan(&count); err != nil {
		return err
	}
	if count == 0 {
		defaults := []models.AccessRule{
			{
				Scope:       models.ScopeGlobal,
				TargetGroup: models.PersonTypeStudent,
				DaysOfWeek:  "1,2,3,4,5,6",
				StartTime:   "07:00",
				EndTime:     "20:30",
				Direction:   models.DirectionBoth,
				Active:      true,
			},
			{
				Scope:       models.ScopeGlobal,
				TargetGroup: models.PersonTypeParent,
				DaysOfWeek:  "1,2,3,4,5,6",
				StartTime:   "07:30",
				EndTime:     "08:30",
				Direction:   models.DirectionBoth,
				Active:      true,
			},
			{
				Scope:       models.ScopeGlobal,
				TargetGroup: models.PersonTypeParent,
				DaysOfWeek:  "1,2,3,4,5,6",
				StartTime:   "13:00",
				EndTime:     "18:00",
				Direction:   models.DirectionBoth,
				Active:      true,
			},
		}
		for _, r := range defaults {
			if _, err := s.CreateAccessRule(r); err != nil {
				return err
			}
		}
	}
	return nil
}

// GenerateSecureToken returns a URL-safe random hex token (e.g. 24 bytes -> 48 chars).
func GenerateSecureToken(numBytes int) string {
	b := make([]byte, numBytes)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// GeneratePairingCode returns a 6-character uppercase alphanumeric code.
func GeneratePairingCode() string {
	const alphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	out := make([]byte, 6)
	for i := range b {
		out[i] = alphabet[int(b[i])%len(alphabet)]
	}
	return string(out)
}

// --- Known Users & Class Managers ---

func (s *Store) UpsertKnownUser(u models.KnownUser) error {
	_, err := s.DB.Exec(`
		INSERT INTO known_users (sub, email, name, roles, last_login)
		VALUES (?, ?, ?, ?, CURRENT_TIMESTAMP)
		ON CONFLICT(sub) DO UPDATE SET
			email = excluded.email,
			name = excluded.name,
			roles = excluded.roles,
			last_login = CURRENT_TIMESTAMP`,
		u.Sub, strings.ToLower(strings.TrimSpace(u.Email)), u.Name, u.Roles,
	)
	return err
}

func (s *Store) ListKnownUsers() ([]models.KnownUser, error) {
	rows, err := s.DB.Query(`SELECT sub, email, name, roles, last_login FROM known_users ORDER BY name, email`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []models.KnownUser
	for rows.Next() {
		var u models.KnownUser
		if err := rows.Scan(&u.Sub, &u.Email, &u.Name, &u.Roles, &u.LastLogin); err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

func (s *Store) AssignClassManager(m models.ClassManager) error {
	_, err := s.DB.Exec(`
		INSERT OR IGNORE INTO class_managers (class_id, user_sub, user_email, user_name)
		VALUES (?, ?, ?, ?)`,
		m.ClassID, strings.TrimSpace(m.UserSub), strings.ToLower(strings.TrimSpace(m.UserEmail)), strings.TrimSpace(m.UserName),
	)
	return err
}

func (s *Store) RemoveClassManager(id int64) error {
	_, err := s.DB.Exec(`DELETE FROM class_managers WHERE id = ?`, id)
	return err
}

func (s *Store) ListClassManagers(classID int64) ([]models.ClassManager, error) {
	rows, err := s.DB.Query(`SELECT id, class_id, user_sub, user_email, user_name FROM class_managers WHERE class_id = ? ORDER BY user_name, user_email`, classID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []models.ClassManager
	for rows.Next() {
		var m models.ClassManager
		if err := rows.Scan(&m.ID, &m.ClassID, &m.UserSub, &m.UserEmail, &m.UserName); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (s *Store) GetManagedClassIDs(sub, email string) ([]int64, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	rows, err := s.DB.Query(`
		SELECT DISTINCT class_id FROM class_managers
		WHERE (user_sub != '' AND user_sub = ?) OR (user_email != '' AND LOWER(user_email) = ?)`,
		sub, email,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// --- Classes ---

func (s *Store) CreateClass(name, description string) (int64, error) {
	res, err := s.DB.Exec(`INSERT INTO classes (name, description) VALUES (?, ?)`, strings.TrimSpace(name), strings.TrimSpace(description))
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func (s *Store) UpdateClass(id int64, name, description string) error {
	_, err := s.DB.Exec(`UPDATE classes SET name = ?, description = ? WHERE id = ?`, strings.TrimSpace(name), strings.TrimSpace(description), id)
	return err
}

func (s *Store) DeleteClass(id int64) error {
	_, err := s.DB.Exec(`DELETE FROM classes WHERE id = ?`, id)
	return err
}

func (s *Store) GetClass(id int64) (*models.Class, error) {
	var c models.Class
	err := s.DB.QueryRow(`SELECT id, name, description, created_at FROM classes WHERE id = ?`, id).
		Scan(&c.ID, &c.Name, &c.Description, &c.CreatedAt)
	if err != nil {
		return nil, err
	}
	return &c, nil
}

func (s *Store) ListClasses(filterIDs []int64) ([]models.Class, error) {
	query := `SELECT id, name, description, created_at FROM classes`
	var args []any
	if filterIDs != nil {
		if len(filterIDs) == 0 {
			return nil, nil
		}
		placeholders := make([]string, len(filterIDs))
		for i, id := range filterIDs {
			placeholders[i] = "?"
			args = append(args, id)
		}
		query += ` WHERE id IN (` + strings.Join(placeholders, ",") + `)`
	}
	query += ` ORDER BY name`
	rows, err := s.DB.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []models.Class
	for rows.Next() {
		var c models.Class
		if err := rows.Scan(&c.ID, &c.Name, &c.Description, &c.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// --- Students ---

func (s *Store) CreateStudent(st models.Student) (int64, error) {
	if st.QRToken == "" {
		st.QRToken = GenerateSecureToken(16)
	}
	if st.CustomRulesJSON == "" {
		st.CustomRulesJSON = "[]"
	}
	res, err := s.DB.Exec(`
		INSERT INTO students (class_id, first_name, last_name, email, qr_token, qr_active, custom_rules_json)
		VALUES (?, ?, ?, ?, ?, ?, ?)`,
		st.ClassID, strings.TrimSpace(st.FirstName), strings.TrimSpace(st.LastName),
		strings.TrimSpace(st.Email), st.QRToken, boolToInt(st.QRActive), st.CustomRulesJSON,
	)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func (s *Store) GetStudent(id int64) (*models.Student, error) {
	var st models.Student
	var active int
	err := s.DB.QueryRow(`
		SELECT s.id, s.class_id, c.name, s.first_name, s.last_name, s.email, s.qr_token, s.qr_active, s.custom_rules_json, s.created_at
		FROM students s JOIN classes c ON c.id = s.class_id
		WHERE s.id = ?`, id).
		Scan(&st.ID, &st.ClassID, &st.ClassName, &st.FirstName, &st.LastName, &st.Email, &st.QRToken, &active, &st.CustomRulesJSON, &st.CreatedAt)
	if err != nil {
		return nil, err
	}
	st.QRActive = active == 1
	return &st, nil
}

func (s *Store) GetStudentByToken(token string) (*models.Student, error) {
	var st models.Student
	var active int
	err := s.DB.QueryRow(`
		SELECT s.id, s.class_id, c.name, s.first_name, s.last_name, s.email, s.qr_token, s.qr_active, s.custom_rules_json, s.created_at
		FROM students s JOIN classes c ON c.id = s.class_id
		WHERE s.qr_token = ?`, token).
		Scan(&st.ID, &st.ClassID, &st.ClassName, &st.FirstName, &st.LastName, &st.Email, &st.QRToken, &active, &st.CustomRulesJSON, &st.CreatedAt)
	if err != nil {
		return nil, err
	}
	st.QRActive = active == 1
	return &st, nil
}

func (s *Store) ListStudentsByClass(classID int64) ([]models.Student, error) {
	rows, err := s.DB.Query(`
		SELECT s.id, s.class_id, c.name, s.first_name, s.last_name, s.email, s.qr_token, s.qr_active, s.custom_rules_json, s.created_at
		FROM students s JOIN classes c ON c.id = s.class_id
		WHERE s.class_id = ?
		ORDER BY s.last_name, s.first_name`, classID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []models.Student
	for rows.Next() {
		var st models.Student
		var active int
		if err := rows.Scan(&st.ID, &st.ClassID, &st.ClassName, &st.FirstName, &st.LastName, &st.Email, &st.QRToken, &active, &st.CustomRulesJSON, &st.CreatedAt); err != nil {
			return nil, err
		}
		st.QRActive = active == 1
		out = append(out, st)
	}
	return out, rows.Err()
}

func (s *Store) UpdateStudentCustomRules(id int64, customJSON string) error {
	_, err := s.DB.Exec(`UPDATE students SET custom_rules_json = ? WHERE id = ?`, customJSON, id)
	return err
}

func (s *Store) ToggleStudentQR(id int64, active bool) error {
	_, err := s.DB.Exec(`UPDATE students SET qr_active = ? WHERE id = ?`, boolToInt(active), id)
	return err
}

func (s *Store) RegenerateStudentToken(id int64) (string, error) {
	tok := GenerateSecureToken(16)
	_, err := s.DB.Exec(`UPDATE students SET qr_token = ? WHERE id = ?`, tok, id)
	return tok, err
}

func (s *Store) DeleteStudent(id int64) error {
	_, err := s.DB.Exec(`DELETE FROM students WHERE id = ?`, id)
	return err
}

// --- Parents ---

func (s *Store) CreateParent(p models.Parent) (int64, error) {
	if p.QRToken == "" {
		p.QRToken = GenerateSecureToken(16)
	}
	if p.CustomRulesJSON == "" {
		p.CustomRulesJSON = "[]"
	}
	if p.Relation == "" {
		p.Relation = "Rodzic"
	}
	res, err := s.DB.Exec(`
		INSERT INTO parents (student_id, first_name, last_name, relation, email, qr_token, qr_active, custom_rules_json)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		p.StudentID, strings.TrimSpace(p.FirstName), strings.TrimSpace(p.LastName),
		strings.TrimSpace(p.Relation), strings.TrimSpace(p.Email), p.QRToken, boolToInt(p.QRActive), p.CustomRulesJSON,
	)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func (s *Store) GetParent(id int64) (*models.Parent, error) {
	var p models.Parent
	var active int
	err := s.DB.QueryRow(`
		SELECT p.id, p.student_id, s.first_name || ' ' || s.last_name, c.name, c.id,
		       p.first_name, p.last_name, p.relation, p.email, p.qr_token, p.qr_active, p.custom_rules_json, p.created_at
		FROM parents p
		JOIN students s ON s.id = p.student_id
		JOIN classes c ON c.id = s.class_id
		WHERE p.id = ?`, id).
		Scan(&p.ID, &p.StudentID, &p.StudentName, &p.ClassName, &p.ClassID,
			&p.FirstName, &p.LastName, &p.Relation, &p.Email, &p.QRToken, &active, &p.CustomRulesJSON, &p.CreatedAt)
	if err != nil {
		return nil, err
	}
	p.QRActive = active == 1
	return &p, nil
}

func (s *Store) GetParentByToken(token string) (*models.Parent, error) {
	var p models.Parent
	var active int
	err := s.DB.QueryRow(`
		SELECT p.id, p.student_id, s.first_name || ' ' || s.last_name, c.name, c.id,
		       p.first_name, p.last_name, p.relation, p.email, p.qr_token, p.qr_active, p.custom_rules_json, p.created_at
		FROM parents p
		JOIN students s ON s.id = p.student_id
		JOIN classes c ON c.id = s.class_id
		WHERE p.qr_token = ?`, token).
		Scan(&p.ID, &p.StudentID, &p.StudentName, &p.ClassName, &p.ClassID,
			&p.FirstName, &p.LastName, &p.Relation, &p.Email, &p.QRToken, &active, &p.CustomRulesJSON, &p.CreatedAt)
	if err != nil {
		return nil, err
	}
	p.QRActive = active == 1
	return &p, nil
}

func (s *Store) ListParentsByClass(classID int64) ([]models.Parent, error) {
	rows, err := s.DB.Query(`
		SELECT p.id, p.student_id, s.first_name || ' ' || s.last_name, c.name, c.id,
		       p.first_name, p.last_name, p.relation, p.email, p.qr_token, p.qr_active, p.custom_rules_json, p.created_at
		FROM parents p
		JOIN students s ON s.id = p.student_id
		JOIN classes c ON c.id = s.class_id
		WHERE s.class_id = ?
		ORDER BY s.last_name, p.last_name, p.first_name`, classID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []models.Parent
	for rows.Next() {
		var p models.Parent
		var active int
		if err := rows.Scan(&p.ID, &p.StudentID, &p.StudentName, &p.ClassName, &p.ClassID,
			&p.FirstName, &p.LastName, &p.Relation, &p.Email, &p.QRToken, &active, &p.CustomRulesJSON, &p.CreatedAt); err != nil {
			return nil, err
		}
		p.QRActive = active == 1
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *Store) UpdateParentCustomRules(id int64, customJSON string) error {
	_, err := s.DB.Exec(`UPDATE parents SET custom_rules_json = ? WHERE id = ?`, customJSON, id)
	return err
}

func (s *Store) ToggleParentQR(id int64, active bool) error {
	_, err := s.DB.Exec(`UPDATE parents SET qr_active = ? WHERE id = ?`, boolToInt(active), id)
	return err
}

func (s *Store) RegenerateParentToken(id int64) (string, error) {
	tok := GenerateSecureToken(16)
	_, err := s.DB.Exec(`UPDATE parents SET qr_token = ? WHERE id = ?`, tok, id)
	return tok, err
}

func (s *Store) DeleteParent(id int64) error {
	_, err := s.DB.Exec(`DELETE FROM parents WHERE id = ?`, id)
	return err
}

// --- Guest Passes ---

func (s *Store) CreateGuestPass(g models.GuestPass) (int64, error) {
	if g.QRToken == "" {
		g.QRToken = GenerateSecureToken(16)
	}
	if g.AllowedHoursJSON == "" {
		g.AllowedHoursJSON = `[{"days":[1,2,3,4,5,6,7],"start_time":"07:00","end_time":"21:00","direction":"BOTH"}]`
	}
	res, err := s.DB.Exec(`
		INSERT INTO guest_passes (label, guest_name, qr_token, valid_from, valid_until, allowed_hours_json, active)
		VALUES (?, ?, ?, ?, ?, ?, ?)`,
		strings.TrimSpace(g.Label), strings.TrimSpace(g.GuestName), g.QRToken,
		g.ValidFrom, g.ValidUntil, g.AllowedHoursJSON, boolToInt(g.Active),
	)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func (s *Store) GetGuestPass(id int64) (*models.GuestPass, error) {
	var g models.GuestPass
	var active int
	err := s.DB.QueryRow(`SELECT id, label, guest_name, qr_token, valid_from, valid_until, allowed_hours_json, active, created_at FROM guest_passes WHERE id = ?`, id).
		Scan(&g.ID, &g.Label, &g.GuestName, &g.QRToken, &g.ValidFrom, &g.ValidUntil, &g.AllowedHoursJSON, &active, &g.CreatedAt)
	if err != nil {
		return nil, err
	}
	g.Active = active == 1
	return &g, nil
}

func (s *Store) GetGuestPassByToken(token string) (*models.GuestPass, error) {
	var g models.GuestPass
	var active int
	err := s.DB.QueryRow(`SELECT id, label, guest_name, qr_token, valid_from, valid_until, allowed_hours_json, active, created_at FROM guest_passes WHERE qr_token = ?`, token).
		Scan(&g.ID, &g.Label, &g.GuestName, &g.QRToken, &g.ValidFrom, &g.ValidUntil, &g.AllowedHoursJSON, &active, &g.CreatedAt)
	if err != nil {
		return nil, err
	}
	g.Active = active == 1
	return &g, nil
}

func (s *Store) ListGuestPasses() ([]models.GuestPass, error) {
	rows, err := s.DB.Query(`SELECT id, label, guest_name, qr_token, valid_from, valid_until, allowed_hours_json, active, created_at FROM guest_passes ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []models.GuestPass
	for rows.Next() {
		var g models.GuestPass
		var active int
		if err := rows.Scan(&g.ID, &g.Label, &g.GuestName, &g.QRToken, &g.ValidFrom, &g.ValidUntil, &g.AllowedHoursJSON, &active, &g.CreatedAt); err != nil {
			return nil, err
		}
		g.Active = active == 1
		out = append(out, g)
	}
	return out, rows.Err()
}

func (s *Store) ToggleGuestPass(id int64, active bool) error {
	_, err := s.DB.Exec(`UPDATE guest_passes SET active = ? WHERE id = ?`, boolToInt(active), id)
	return err
}

func (s *Store) DeleteGuestPass(id int64) error {
	_, err := s.DB.Exec(`DELETE FROM guest_passes WHERE id = ?`, id)
	return err
}

// --- Access Rules ---

func (s *Store) CreateAccessRule(r models.AccessRule) (int64, error) {
	res, err := s.DB.Exec(`
		INSERT INTO access_rules (scope, target_group, class_id, person_type, person_id, days_of_week, start_time, end_time, direction, active)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		r.Scope, r.TargetGroup, r.ClassID, r.PersonType, r.PersonID, r.DaysOfWeek, r.StartTime, r.EndTime, r.Direction, boolToInt(r.Active),
	)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

func (s *Store) DeleteAccessRule(id int64) error {
	_, err := s.DB.Exec(`DELETE FROM access_rules WHERE id = ?`, id)
	return err
}

func (s *Store) ListAccessRules(scope string, classID int64) ([]models.AccessRule, error) {
	query := `SELECT id, scope, target_group, class_id, person_type, person_id, days_of_week, start_time, end_time, direction, active FROM access_rules WHERE 1=1`
	var args []any
	if scope != "" {
		query += ` AND scope = ?`
		args = append(args, scope)
	}
	if classID > 0 {
		query += ` AND class_id = ?`
		args = append(args, classID)
	}
	query += ` ORDER BY target_group, start_time`
	rows, err := s.DB.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []models.AccessRule
	for rows.Next() {
		var r models.AccessRule
		var active int
		if err := rows.Scan(&r.ID, &r.Scope, &r.TargetGroup, &r.ClassID, &r.PersonType, &r.PersonID, &r.DaysOfWeek, &r.StartTime, &r.EndTime, &r.Direction, &active); err != nil {
			return nil, err
		}
		r.Active = active == 1
		out = append(out, r)
	}
	return out, rows.Err()
}

// --- Terminals ---

func (s *Store) RegisterOrGetPendingTerminal(pairingCode string) (*models.Terminal, error) {
	var t models.Terminal
	var online int
	err := s.DB.QueryRow(`SELECT id, name, location, pairing_code, api_token, default_direction, last_sync_at, is_online, pending_count, created_at FROM terminals WHERE pairing_code = ?`, pairingCode).
		Scan(&t.ID, &t.Name, &t.Location, &t.PairingCode, &t.APIToken, &t.DefaultDirection, &t.LastSyncAt, &online, &t.PendingCount, &t.CreatedAt)
	if err == nil {
		t.IsOnline = online == 1
		return &t, nil
	}
	if err != sql.ErrNoRows {
		return nil, err
	}
	res, err := s.DB.Exec(`INSERT INTO terminals (name, location, pairing_code, default_direction) VALUES ('', '', ?, 'AUTO')`, pairingCode)
	if err != nil {
		return nil, err
	}
	id, _ := res.LastInsertId()
	return &models.Terminal{ID: id, PairingCode: pairingCode, DefaultDirection: models.DirectionAuto}, nil
}

func (s *Store) PairTerminal(pairingCode, name, location, direction string) (*models.Terminal, error) {
	pairingCode = strings.ToUpper(strings.TrimSpace(pairingCode))
	if direction == "" {
		direction = models.DirectionAuto
	}
	apiToken := GenerateSecureToken(24)

	var id int64
	err := s.DB.QueryRow(`SELECT id FROM terminals WHERE pairing_code = ?`, pairingCode).Scan(&id)
	if err == sql.ErrNoRows {
		res, err := s.DB.Exec(`
			INSERT INTO terminals (name, location, pairing_code, api_token, default_direction)
			VALUES (?, ?, ?, ?, ?)`,
			strings.TrimSpace(name), strings.TrimSpace(location), pairingCode, apiToken, direction,
		)
		if err != nil {
			return nil, err
		}
		id, _ = res.LastInsertId()
	} else if err != nil {
		return nil, err
	} else {
		_, err = s.DB.Exec(`
			UPDATE terminals SET name = ?, location = ?, api_token = ?, default_direction = ?
			WHERE id = ?`,
			strings.TrimSpace(name), strings.TrimSpace(location), apiToken, direction, id,
		)
		if err != nil {
			return nil, err
		}
	}
	return s.GetTerminal(id)
}

func (s *Store) GetTerminal(id int64) (*models.Terminal, error) {
	var t models.Terminal
	var online int
	err := s.DB.QueryRow(`SELECT id, name, location, pairing_code, api_token, default_direction, last_sync_at, is_online, pending_count, created_at FROM terminals WHERE id = ?`, id).
		Scan(&t.ID, &t.Name, &t.Location, &t.PairingCode, &t.APIToken, &t.DefaultDirection, &t.LastSyncAt, &online, &t.PendingCount, &t.CreatedAt)
	if err != nil {
		return nil, err
	}
	t.IsOnline = online == 1
	return &t, nil
}

func (s *Store) GetTerminalByToken(token string) (*models.Terminal, error) {
	if token == "" {
		return nil, sql.ErrNoRows
	}
	var t models.Terminal
	var online int
	err := s.DB.QueryRow(`SELECT id, name, location, pairing_code, api_token, default_direction, last_sync_at, is_online, pending_count, created_at FROM terminals WHERE api_token = ?`, token).
		Scan(&t.ID, &t.Name, &t.Location, &t.PairingCode, &t.APIToken, &t.DefaultDirection, &t.LastSyncAt, &online, &t.PendingCount, &t.CreatedAt)
	if err != nil {
		return nil, err
	}
	t.IsOnline = online == 1
	return &t, nil
}

func (s *Store) ListTerminals() ([]models.Terminal, error) {
	rows, err := s.DB.Query(`SELECT id, name, location, pairing_code, api_token, default_direction, last_sync_at, is_online, pending_count, created_at FROM terminals ORDER BY created_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []models.Terminal
	for rows.Next() {
		var t models.Terminal
		var online int
		if err := rows.Scan(&t.ID, &t.Name, &t.Location, &t.PairingCode, &t.APIToken, &t.DefaultDirection, &t.LastSyncAt, &online, &t.PendingCount, &t.CreatedAt); err != nil {
			return nil, err
		}
		t.IsOnline = online == 1
		out = append(out, t)
	}
	return out, rows.Err()
}

func (s *Store) DeleteTerminal(id int64) error {
	_, err := s.DB.Exec(`DELETE FROM terminals WHERE id = ?`, id)
	return err
}

func (s *Store) UpdateTerminalSync(id int64, pendingCount int) error {
	_, err := s.DB.Exec(`UPDATE terminals SET last_sync_at = CURRENT_TIMESTAMP, is_online = 1, pending_count = ? WHERE id = ?`, pendingCount, id)
	return err
}

// --- Sync Snapshot ---

func (s *Store) BuildSyncSnapshot(t *models.Terminal) (*models.SyncSnapshot, error) {
	allRules, err := s.ListAccessRules("", 0)
	if err != nil {
		return nil, err
	}

	var globalStudent, globalParent []models.AccessRule
	classStudent := map[int64][]models.AccessRule{}
	classParent := map[int64][]models.AccessRule{}
	personRules := map[string][]models.AccessRule{}

	for _, r := range allRules {
		if !r.Active {
			continue
		}
		switch r.Scope {
		case models.ScopeGlobal:
			if r.TargetGroup == models.PersonTypeStudent {
				globalStudent = append(globalStudent, r)
			} else if r.TargetGroup == models.PersonTypeParent {
				globalParent = append(globalParent, r)
			}
		case models.ScopeClass:
			if r.TargetGroup == models.PersonTypeStudent {
				classStudent[r.ClassID] = append(classStudent[r.ClassID], r)
			} else if r.TargetGroup == models.PersonTypeParent {
				classParent[r.ClassID] = append(classParent[r.ClassID], r)
			}
		case models.ScopePerson:
			key := fmt.Sprintf("%s:%d", r.PersonType, r.PersonID)
			personRules[key] = append(personRules[key], r)
		}
	}

	var tokens []models.SyncTokenRecord

	// Students
	sRows, err := s.DB.Query(`
		SELECT s.id, s.class_id, c.name, s.first_name, s.last_name, s.qr_token, s.qr_active, s.custom_rules_json
		FROM students s JOIN classes c ON c.id = s.class_id`)
	if err != nil {
		return nil, err
	}
	for sRows.Next() {
		var id, classID int64
		var className, first, last, tok, customJSON string
		var active int
		if err := sRows.Scan(&id, &classID, &className, &first, &last, &tok, &active, &customJSON); err != nil {
			_ = sRows.Close()
			return nil, err
		}
		key := fmt.Sprintf("%s:%d", models.PersonTypeStudent, id)
		resolved := rules.ResolvePersonRules(customJSON, personRules[key], classStudent[classID], globalStudent)
		tokens = append(tokens, models.SyncTokenRecord{
			QRToken:    tok,
			PersonType: models.PersonTypeStudent,
			PersonID:   id,
			PersonName: first + " " + last,
			ClassID:    classID,
			ClassName:  className,
			Active:     active == 1,
			Rules:      resolved,
		})
	}
	_ = sRows.Close()

	// Parents
	pRows, err := s.DB.Query(`
		SELECT p.id, s.class_id, c.name, p.first_name, p.last_name, p.relation, p.qr_token, p.qr_active, p.custom_rules_json
		FROM parents p
		JOIN students s ON s.id = p.student_id
		JOIN classes c ON c.id = s.class_id`)
	if err != nil {
		return nil, err
	}
	for pRows.Next() {
		var id, classID int64
		var className, first, last, rel, tok, customJSON string
		var active int
		if err := pRows.Scan(&id, &classID, &className, &first, &last, &rel, &tok, &active, &customJSON); err != nil {
			_ = pRows.Close()
			return nil, err
		}
		key := fmt.Sprintf("%s:%d", models.PersonTypeParent, id)
		resolved := rules.ResolvePersonRules(customJSON, personRules[key], classParent[classID], globalParent)
		tokens = append(tokens, models.SyncTokenRecord{
			QRToken:    tok,
			PersonType: models.PersonTypeParent,
			PersonID:   id,
			PersonName: first + " " + last,
			Relation:   rel,
			ClassID:    classID,
			ClassName:  className,
			Active:     active == 1,
			Rules:      resolved,
		})
	}
	_ = pRows.Close()

	// Guest passes
	guests, err := s.ListGuestPasses()
	if err != nil {
		return nil, err
	}
	for _, g := range guests {
		vf := g.ValidFrom
		vu := g.ValidUntil
		tokens = append(tokens, models.SyncTokenRecord{
			QRToken:    g.QRToken,
			PersonType: models.PersonTypeGuest,
			PersonID:   g.ID,
			PersonName: g.GuestName,
			Relation:   g.Label,
			ClassName:  "Gość",
			Active:     g.Active,
			ValidFrom:  &vf,
			ValidUntil: &vu,
			Rules:      rules.ParseTimeWindowsJSON(g.AllowedHoursJSON),
		})
	}

	_ = s.UpdateTerminalSync(t.ID, t.PendingCount)

	// Populate last_direction_today for each person from today's ALLOWED logs
	today := time.Now().In(rules.WarsawLocation()).Format("2006-01-02")
	lastDirs := map[string]string{}
	if lRows, err := s.DB.Query(`
		SELECT person_type, person_id, direction
		FROM access_logs
		WHERE status = 'ALLOWED' AND substr(scanned_at, 1, 10) = ?
		ORDER BY scanned_at ASC`, today); err == nil {
		for lRows.Next() {
			var pt, dir string
			var pid int64
			if err := lRows.Scan(&pt, &pid, &dir); err == nil {
				lastDirs[fmt.Sprintf("%s:%d", pt, pid)] = dir
			}
		}
		_ = lRows.Close()
	}
	for i := range tokens {
		key := fmt.Sprintf("%s:%d", tokens[i].PersonType, tokens[i].PersonID)
		if d, ok := lastDirs[key]; ok {
			tokens[i].LastDirectionToday = d
		}
	}

	return &models.SyncSnapshot{
		GeneratedAt:      time.Now().In(rules.WarsawLocation()),
		TerminalID:       t.ID,
		TerminalName:     t.Name,
		DefaultDirection: t.DefaultDirection,
		Tokens:           tokens,
	}, nil
}

// --- Access Logs & Occupancy & Timeline ---

func (s *Store) InsertAccessLogBatch(terminalID int64, batch models.TerminalLogBatch) (int, error) {
	tx, err := s.DB.Begin()
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()

	stmt, err := tx.Prepare(`
		INSERT OR IGNORE INTO access_logs (event_uuid, terminal_id, person_type, person_id, person_name, class_name, direction, status, deny_reason, scanned_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return 0, err
	}
	defer stmt.Close()

	inserted := 0
	loc := rules.WarsawLocation()
	for _, ev := range batch.Events {
		scannedStr := ev.ScannedAt.In(loc).Format(time.RFC3339)
		res, err := stmt.Exec(ev.EventUUID, terminalID, ev.PersonType, ev.PersonID, ev.PersonName, ev.ClassName, ev.Direction, ev.Status, ev.DenyReason, scannedStr)
		if err != nil {
			return 0, err
		}
		if n, _ := res.RowsAffected(); n > 0 {
			inserted++
		}
	}

	if _, err := tx.Exec(`UPDATE terminals SET last_sync_at = CURRENT_TIMESTAMP, is_online = 1, pending_count = ? WHERE id = ?`, batch.PendingCount, terminalID); err != nil {
		return 0, err
	}

	if err := tx.Commit(); err != nil {
		return 0, err
	}
	return inserted, nil
}

type LogFilter struct {
	Date               string
	ClassName          string
	PersonType         string
	Status             string
	Search             string
	AllowedClassNames  []string // nil means all classes allowed
	Limit              int
}

func (s *Store) ListAccessLogs(f LogFilter) ([]models.AccessLog, error) {
	query := `
		SELECT l.id, l.event_uuid, l.terminal_id, COALESCE(t.name, ''), l.person_type, l.person_id, l.person_name, l.class_name, l.direction, l.status, l.deny_reason, l.scanned_at
		FROM access_logs l
		LEFT JOIN terminals t ON t.id = l.terminal_id
		WHERE 1=1`
	var args []any

	if f.Date != "" {
		query += ` AND substr(l.scanned_at, 1, 10) = ?`
		args = append(args, f.Date)
	}
	if f.ClassName != "" {
		query += ` AND l.class_name = ?`
		args = append(args, f.ClassName)
	}
	if f.PersonType != "" {
		query += ` AND l.person_type = ?`
		args = append(args, f.PersonType)
	}
	if f.Status != "" {
		query += ` AND l.status = ?`
		args = append(args, f.Status)
	}
	if f.Search != "" {
		query += ` AND LOWER(l.person_name) LIKE ?`
		args = append(args, "%"+strings.ToLower(strings.TrimSpace(f.Search))+"%")
	}
	if f.AllowedClassNames != nil {
		if len(f.AllowedClassNames) == 0 {
			return nil, nil
		}
		ph := make([]string, len(f.AllowedClassNames))
		for i, cn := range f.AllowedClassNames {
			ph[i] = "?"
			args = append(args, cn)
		}
		query += ` AND l.class_name IN (` + strings.Join(ph, ",") + `)`
	}

	limit := f.Limit
	if limit <= 0 {
		limit = 200
	}
	query += fmt.Sprintf(` ORDER BY l.scanned_at DESC LIMIT %d`, limit)

	rows, err := s.DB.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []models.AccessLog
	for rows.Next() {
		var l models.AccessLog
		if err := rows.Scan(&l.ID, &l.EventUUID, &l.TerminalID, &l.Terminal, &l.PersonType, &l.PersonID, &l.PersonName, &l.ClassName, &l.Direction, &l.Status, &l.DenyReason, &l.ScannedAt); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// OccupancyPerson represents a person currently inside the school building today.
type OccupancyPerson struct {
	PersonType string    `json:"person_type"`
	PersonID   int64     `json:"person_id"`
	PersonName string    `json:"person_name"`
	ClassName  string    `json:"class_name"`
	EnteredAt  time.Time `json:"entered_at"`
}

func (s *Store) GetCurrentOccupancy(todayDate string) ([]OccupancyPerson, error) {
	rows, err := s.DB.Query(`
		SELECT person_type, person_id, person_name, class_name, direction, scanned_at
		FROM access_logs
		WHERE status = 'ALLOWED' AND substr(scanned_at, 1, 10) = ?
		ORDER BY scanned_at ASC`, todayDate)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	type state struct {
		person OccupancyPerson
		inside bool
	}
	m := map[string]*state{}
	var order []string

	for rows.Next() {
		var pType, pName, cName, dir string
		var pID int64
		var scannedAt time.Time
		if err := rows.Scan(&pType, &pID, &pName, &cName, &dir, &scannedAt); err != nil {
			return nil, err
		}
		key := fmt.Sprintf("%s:%d:%s", pType, pID, pName)
		st, ok := m[key]
		if !ok {
			st = &state{person: OccupancyPerson{PersonType: pType, PersonID: pID, PersonName: pName, ClassName: cName}}
			m[key] = st
			order = append(order, key)
		}
		if dir == models.DirectionIn {
			st.inside = true
			st.person.EnteredAt = scannedAt
		} else if dir == models.DirectionOut {
			st.inside = false
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	var inside []OccupancyPerson
	for _, k := range order {
		if m[k].inside {
			inside = append(inside, m[k].person)
		}
	}
	return inside, nil
}

// TimelineSegment is a single green presence block on the 07:00-21:00 bar.
type TimelineSegment struct {
	LeftPct  float64 `json:"left_pct"`
	WidthPct float64 `json:"width_pct"`
	Tooltip  string  `json:"tooltip"`
	Ongoing  bool    `json:"ongoing"`
}

// TimelineRow represents one student's row in "Paseczek obecności".
type TimelineRow struct {
	StudentID   int64             `json:"student_id"`
	StudentName string            `json:"student_name"`
	ClassName   string            `json:"class_name"`
	Segments    []TimelineSegment `json:"segments"`
	ParentNotes []string          `json:"parent_notes"`
}

func (s *Store) BuildAttendanceTimeline(dateStr string, classID int64) ([]TimelineRow, error) {
	students, err := s.ListStudentsByClass(classID)
	if err != nil {
		return nil, err
	}
	if len(students) == 0 {
		return nil, nil
	}

	parents, err := s.ListParentsByClass(classID)
	if err != nil {
		return nil, err
	}
	parentToStudent := map[int64]int64{}
	parentRelation := map[int64]string{}
	for _, p := range parents {
		parentToStudent[p.ID] = p.StudentID
		parentRelation[p.ID] = p.FullName() + " (" + p.Relation + ")"
	}

	loc := rules.WarsawLocation()
	dayStart, err := time.ParseInLocation("2006-01-02", dateStr, loc)
	if err != nil {
		dayStart = time.Now().In(loc)
		dayStart = time.Date(dayStart.Year(), dayStart.Month(), dayStart.Day(), 0, 0, 0, 0, loc)
	}
	barStart := dayStart.Add(7 * time.Hour)  // 07:00
	barEnd := dayStart.Add(21 * time.Hour)   // 21:00
	totalMinutes := 14.0 * 60.0              // 840 minutes

	now := time.Now().In(loc)
	isToday := now.Format("2006-01-02") == dayStart.Format("2006-01-02")

	// Fetch all ALLOWED logs for that date & class
	c, err := s.GetClass(classID)
	if err != nil {
		return nil, err
	}

	rows, err := s.DB.Query(`
		SELECT person_type, person_id, direction, scanned_at
		FROM access_logs
		WHERE status = 'ALLOWED' AND class_name = ? AND substr(scanned_at, 1, 10) = ?
		ORDER BY scanned_at ASC`, c.Name, dateStr)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	type scanEv struct {
		dir string
		at  time.Time
	}
	studentScans := map[int64][]scanEv{}
	parentNotes := map[int64][]string{}

	for rows.Next() {
		var pType, dir string
		var pID int64
		var at time.Time
		if err := rows.Scan(&pType, &pID, &dir, &at); err != nil {
			return nil, err
		}
		atLocal := at.In(loc)
		if pType == models.PersonTypeStudent {
			studentScans[pID] = append(studentScans[pID], scanEv{dir: dir, at: atLocal})
		} else if pType == models.PersonTypeParent {
			if stID, ok := parentToStudent[pID]; ok {
				action := "wejście rodzica"
				if dir == models.DirectionOut {
					action = "wyjście rodzica"
				}
				parentNotes[stID] = append(parentNotes[stID], fmt.Sprintf("%s: %s (%s)", atLocal.Format("15:04"), parentRelation[pID], action))
			}
		}
	}

	var result []TimelineRow
	for _, st := range students {
		row := TimelineRow{
			StudentID:   st.ID,
			StudentName: st.FullName(),
			ClassName:   st.ClassName,
			ParentNotes: parentNotes[st.ID],
		}

		evs := studentScans[st.ID]
		var inTime *time.Time
		for _, ev := range evs {
			if ev.dir == models.DirectionIn {
				if inTime == nil {
					t := ev.at
					inTime = &t
				}
			} else if ev.dir == models.DirectionOut {
				if inTime != nil {
					seg := makeSegment(*inTime, ev.at, barStart, barEnd, totalMinutes, false, parentNotes[st.ID])
					row.Segments = append(row.Segments, seg)
					inTime = nil
				}
			}
		}
		if inTime != nil {
			endT := barEnd
			if isToday && now.Before(barEnd) {
				endT = now
			}
			if endT.Before(*inTime) {
				endT = inTime.Add(5 * time.Minute)
			}
			seg := makeSegment(*inTime, endT, barStart, barEnd, totalMinutes, isToday, parentNotes[st.ID])
			row.Segments = append(row.Segments, seg)
		}

		result = append(result, row)
	}
	return result, nil
}

func makeSegment(start, end, barStart, barEnd time.Time, totalMinutes float64, ongoing bool, notes []string) TimelineSegment {
	clampedStart := start
	if clampedStart.Before(barStart) {
		clampedStart = barStart
	}
	clampedEnd := end
	if clampedEnd.After(barEnd) {
		clampedEnd = barEnd
	}
	if clampedEnd.Before(clampedStart) {
		clampedEnd = clampedStart.Add(2 * time.Minute)
	}

	leftMin := clampedStart.Sub(barStart).Minutes()
	durMin := clampedEnd.Sub(clampedStart).Minutes()
	if durMin < 4 {
		durMin = 4
	}

	leftPct := (leftMin / totalMinutes) * 100.0
	widthPct := (durMin / totalMinutes) * 100.0
	if leftPct+widthPct > 100.0 {
		widthPct = 100.0 - leftPct
	}

	tooltip := fmt.Sprintf("Wejście: %s", start.Format("15:04"))
	if ongoing {
		tooltip += " (nadal w szkole)"
	} else {
		tooltip += fmt.Sprintf(" • Wyjście: %s", end.Format("15:04"))
	}
	if len(notes) > 0 {
		tooltip += " | " + strings.Join(notes, "; ")
	}

	return TimelineSegment{
		LeftPct:  leftPct,
		WidthPct: widthPct,
		Tooltip:  tooltip,
		Ongoing:  ongoing,
	}
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
