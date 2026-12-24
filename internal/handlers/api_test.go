package handlers_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Prakhar7861/expense-api/internal/db"
	"github.com/Prakhar7861/expense-api/internal/handlers"
	"github.com/Prakhar7861/expense-api/internal/middleware"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/joho/godotenv"
)

const testJWTSecret = "integration-test-jwt-secret-key"

var testPool *pgxpool.Pool

func loadTestDSN() (string, error) {
	if explicit := os.Getenv("TEST_DATABASE_URL"); explicit != "" {
		return explicit, nil
	}

	_ = godotenv.Load("../../.env")

	user := os.Getenv("POSTGRES_USER")
	pass := os.Getenv("POSTGRES_PASSWORD")
	if user == "" || pass == "" {
		return "", fmt.Errorf("missing POSTGRES_USER/POSTGRES_PASSWORD in ../../.env (or set TEST_DATABASE_URL)")
	}

	host := os.Getenv("DB_HOST")
	if host == "" {
		host = "localhost"
	}

	dbName := os.Getenv("TEST_DB_NAME")
	if dbName == "" {
		dbName = "expenses_test"
	}

	u := &url.URL{
		Scheme:   "postgres",
		User:     url.UserPassword(user, pass),
		Host:     host + ":5432",
		Path:     dbName,
		RawQuery: "sslmode=disable",
	}
	return u.String(), nil
}

func TestMain(m *testing.M) {
	dsn, err := loadTestDSN()
	if err != nil {
		log.Fatalf("test config error: %v", err)
	}

	parsed, err := url.Parse(dsn)
	if err != nil {
		log.Fatalf("invalid test DSN: %v", err)
	}
	dbName := strings.TrimPrefix(parsed.Path, "/")
	if !strings.HasSuffix(dbName, "_test") {
		log.Fatalf("refusing to run tests against non-test database %q (name must end in _test)", dbName)
	}

	ctx := context.Background()
	testPool, err = db.Connect(ctx, dsn)
	if err != nil {
		log.Fatalf("connect test db %q failed (did you run CREATE DATABASE %s?): %v", dbName, dbName, err)
	}

	if _, err := testPool.Exec(ctx, `DROP TABLE IF EXISTS expenses; DROP TABLE IF EXISTS users;`); err != nil {
		testPool.Close()
		log.Fatalf("reset schema: %v", err)
	}

	migrationFiles := []string{
		"000001_create_users.up.sql",
		"000002_create_expenses.up.sql",
	}
	for _, name := range migrationFiles {
		sqlBytes, err := os.ReadFile(filepath.Join("..", "..", "migrations", name))
		if err != nil {
			testPool.Close()
			log.Fatalf("read migration %s: %v", name, err)
		}
		if _, err := testPool.Exec(ctx, string(sqlBytes)); err != nil {
			testPool.Close()
			log.Fatalf("apply migration %s: %v", name, err)
		}
	}

	code := m.Run()
	testPool.Close()
	os.Exit(code)
}

func newTestMux(t *testing.T) http.Handler {
	t.Helper()
	if _, err := testPool.Exec(context.Background(), `TRUNCATE TABLE expenses, users CASCADE`); err != nil {
		t.Fatalf("truncate tables: %v", err)
	}

	store := db.NewStore(testPool)
	authHandler := &handlers.AuthHandler{Store: store, JWTSecret: testJWTSecret}
	expenseHandler := &handlers.ExpenseHandler{Store: store}
	adminHandler := &handlers.AdminHandler{Store: store}

	requireAuth := middleware.RequireAuth(testJWTSecret)
	requireAdmin := func(h http.HandlerFunc) http.Handler {
		return middleware.Chain(h, requireAuth, middleware.RequireRole("admin"))
	}

	mux := http.NewServeMux()
	mux.HandleFunc("POST /auth/register", authHandler.Register)
	mux.HandleFunc("POST /auth/login", authHandler.Login)
	mux.Handle("GET /me", requireAuth(http.HandlerFunc(authHandler.Me)))

	mux.Handle("POST /expenses", requireAuth(http.HandlerFunc(expenseHandler.Create)))
	mux.Handle("GET /expenses", requireAuth(http.HandlerFunc(expenseHandler.List)))
	mux.Handle("GET /expenses/summary", requireAuth(http.HandlerFunc(expenseHandler.Summary)))
	mux.Handle("GET /expenses/{id}", requireAuth(http.HandlerFunc(expenseHandler.Get)))
	mux.Handle("PUT /expenses/{id}", requireAuth(http.HandlerFunc(expenseHandler.Update)))
	mux.Handle("DELETE /expenses/{id}", requireAuth(http.HandlerFunc(expenseHandler.Delete)))

	mux.Handle("GET /admin/users", requireAdmin(adminHandler.ListUsers))
	return mux
}

func doJSON(t *testing.T, h http.Handler, method, path, token, body string) *httptest.ResponseRecorder {
	t.Helper()
	var reader *bytes.Buffer
	if body != "" {
		reader = bytes.NewBufferString(body)
	} else {
		reader = bytes.NewBuffer(nil)
	}
	req := httptest.NewRequest(method, path, reader)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func registerAndLogin(t *testing.T, h http.Handler, email, password string) (string, string) {
	t.Helper()
	payload := fmt.Sprintf(`{"email":%q,"password":%q}`, email, password)
	reg := doJSON(t, h, http.MethodPost, "/auth/register", "", payload)
	if reg.Code != http.StatusCreated {
		t.Fatalf("register %s: status %d, body %s", email, reg.Code, reg.Body.String())
	}
	var user db.User
	if err := json.Unmarshal(reg.Body.Bytes(), &user); err != nil {
		t.Fatalf("decode register response: %v", err)
	}

	login := doJSON(t, h, http.MethodPost, "/auth/login", "", payload)
	if login.Code != http.StatusOK {
		t.Fatalf("login %s: status %d, body %s", email, login.Code, login.Body.String())
	}
	var tokResp struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(login.Body.Bytes(), &tokResp); err != nil || tokResp.Token == "" {
		t.Fatalf("invalid login response: %s", login.Body.String())
	}
	return user.ID, tokResp.Token
}

func TestRegisterAndLogin(t *testing.T) {
	h := newTestMux(t)

	reg := doJSON(t, h, http.MethodPost, "/auth/register", "", `{"email":"Alice@Example.com","password":"password123"}`)
	if reg.Code != http.StatusCreated {
		t.Fatalf("register status = %d, want 201 (body: %s)", reg.Code, reg.Body.String())
	}
	if strings.Contains(reg.Body.String(), "password_hash") || strings.Contains(reg.Body.String(), "password123") {
		t.Fatalf("register response leaked password data: %s", reg.Body.String())
	}
	var created db.User
	if err := json.Unmarshal(reg.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode user: %v", err)
	}
	if created.Email != "alice@example.com" {
		t.Fatalf("email = %q, want alice@example.com", created.Email)
	}

	dup := doJSON(t, h, http.MethodPost, "/auth/register", "", `{"email":"alice@example.com","password":"password123"}`)
	if dup.Code != http.StatusConflict {
		t.Fatalf("duplicate register status = %d, want 409", dup.Code)
	}

	okLogin := doJSON(t, h, http.MethodPost, "/auth/login", "", `{"email":"alice@example.com","password":"password123"}`)
	if okLogin.Code != http.StatusOK {
		t.Fatalf("login status = %d, want 200", okLogin.Code)
	}
	var tokResp struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(okLogin.Body.Bytes(), &tokResp); err != nil || tokResp.Token == "" {
		t.Fatalf("missing token in login response: %s", okLogin.Body.String())
	}

	badPass := doJSON(t, h, http.MethodPost, "/auth/login", "", `{"email":"alice@example.com","password":"wrongpassword"}`)
	badEmail := doJSON(t, h, http.MethodPost, "/auth/login", "", `{"email":"nobody@example.com","password":"password123"}`)
	if badPass.Code != http.StatusUnauthorized || badEmail.Code != http.StatusUnauthorized {
		t.Fatalf("bad login statuses = (%d, %d), want (401, 401)", badPass.Code, badEmail.Code)
	}
	if badPass.Body.String() != badEmail.Body.String() {
		t.Fatalf("anti-enumeration failed: wrong pass=%q vs wrong email=%q", badPass.Body.String(), badEmail.Body.String())
	}

	me := doJSON(t, h, http.MethodGet, "/me", tokResp.Token, "")
	if me.Code != http.StatusOK {
		t.Fatalf("GET /me status = %d, want 200", me.Code)
	}
	if strings.Contains(me.Body.String(), "password_hash") {
		t.Fatalf("/me leaked password_hash: %s", me.Body.String())
	}
}

func TestExpenseIsolation(t *testing.T) {
	h := newTestMux(t)
	aliceID, aliceToken := registerAndLogin(t, h, "alice@example.com", "password123")
	bobID, bobToken := registerAndLogin(t, h, "bob@example.com", "password123")

	create := doJSON(t, h, http.MethodPost, "/expenses", aliceToken,
		`{"amount_paise":25050,"category":"food","note":"lunch","spent_on":"2026-12-24"}`)
	if create.Code != http.StatusCreated {
		t.Fatalf("alice create expense status = %d, body %s", create.Code, create.Body.String())
	}
	var aliceExp db.Expense
	if err := json.Unmarshal(create.Body.Bytes(), &aliceExp); err != nil {
		t.Fatalf("decode expense: %v", err)
	}

	// Bob cannot see Alice's expense in list or summary.
	bobList := doJSON(t, h, http.MethodGet, "/expenses", bobToken, "")
	var bobExpenses []db.Expense
	if err := json.Unmarshal(bobList.Body.Bytes(), &bobExpenses); err != nil {
		t.Fatalf("decode bob list: %v", err)
	}
	if len(bobExpenses) != 0 {
		t.Fatalf("bob saw %d expenses, want 0", len(bobExpenses))
	}

	bobSummary := doJSON(t, h, http.MethodGet, "/expenses/summary", bobToken, "")
	var summary []db.ExpenseSummary
	if err := json.Unmarshal(bobSummary.Body.Bytes(), &summary); err != nil {
		t.Fatalf("decode bob summary: %v", err)
	}
	if len(summary) != 0 {
		t.Fatalf("bob summary had %d rows, want 0", len(summary))
	}

	// Bob gets 404 (not 403) when trying to read, edit, or delete Alice's expense.
	if rec := doJSON(t, h, http.MethodGet, "/expenses/"+aliceExp.ID, bobToken, ""); rec.Code != http.StatusNotFound {
		t.Fatalf("bob GET alice expense status = %d, want 404", rec.Code)
	}
	if rec := doJSON(t, h, http.MethodPut, "/expenses/"+aliceExp.ID, bobToken,
		`{"amount_paise":1,"category":"hack","note":"","spent_on":"2026-12-24"}`); rec.Code != http.StatusNotFound {
		t.Fatalf("bob PUT alice expense status = %d, want 404", rec.Code)
	}
	if rec := doJSON(t, h, http.MethodDelete, "/expenses/"+aliceExp.ID, bobToken, ""); rec.Code != http.StatusNotFound {
		t.Fatalf("bob DELETE alice expense status = %d, want 404", rec.Code)
	}

	// Spoofing user_id in request body still assigns the row to the token's user (Bob).
	spoof := doJSON(t, h, http.MethodPost, "/expenses", bobToken,
		fmt.Sprintf(`{"user_id":%q,"amount_paise":999,"category":"spoof","note":"","spent_on":"2026-12-24"}`, aliceID))
	if spoof.Code != http.StatusCreated {
		t.Fatalf("spoof POST status = %d, body %s", spoof.Code, spoof.Body.String())
	}
	var bobExp db.Expense
	if err := json.Unmarshal(spoof.Body.Bytes(), &bobExp); err != nil {
		t.Fatalf("decode spoof expense: %v", err)
	}
	if bobExp.UserID != bobID {
		t.Fatalf("spoofed expense user_id = %q, want bob (%q)", bobExp.UserID, bobID)
	}

	// Alice's expense is untouched, invalid UUID returns 400, and Alice can update & delete it.
	aliceGet := doJSON(t, h, http.MethodGet, "/expenses/"+aliceExp.ID, aliceToken, "")
	if aliceGet.Code != http.StatusOK {
		t.Fatalf("alice GET own expense status = %d, want 200", aliceGet.Code)
	}
	var check db.Expense
	_ = json.Unmarshal(aliceGet.Body.Bytes(), &check)
	if check.AmountPaise != 25050 || check.Note != "lunch" {
		t.Fatalf("alice expense was modified: %+v", check)
	}

	if rec := doJSON(t, h, http.MethodGet, "/expenses/not-a-uuid", aliceToken, ""); rec.Code != http.StatusBadRequest {
		t.Fatalf("invalid UUID status = %d, want 400", rec.Code)
	}
	if rec := doJSON(t, h, http.MethodPut, "/expenses/"+aliceExp.ID, aliceToken,
		`{"amount_paise":29900,"category":"food","note":"lunch + dessert","spent_on":"2026-12-24"}`); rec.Code != http.StatusOK {
		t.Fatalf("alice PUT own expense status = %d, want 200", rec.Code)
	}
	if rec := doJSON(t, h, http.MethodDelete, "/expenses/"+aliceExp.ID, aliceToken, ""); rec.Code != http.StatusNoContent {
		t.Fatalf("alice DELETE own expense status = %d, want 204", rec.Code)
	}
}

func TestExpenseSummary(t *testing.T) {
	h := newTestMux(t)
	_, aliceToken := registerAndLogin(t, h, "alice@example.com", "password123")

	inputs := []string{
		`{"amount_paise":25050,"category":"food","note":"lunch","spent_on":"2026-12-24"}`,
		`{"amount_paise":10000,"category":"food","note":"coffee","spent_on":"2026-12-20"}`,
		`{"amount_paise":50000,"category":"travel","note":"cab","spent_on":"2026-11-15"}`,
	}
	for _, body := range inputs {
		rec := doJSON(t, h, http.MethodPost, "/expenses", aliceToken, body)
		if rec.Code != http.StatusCreated {
			t.Fatalf("create expense status = %d, body %s", rec.Code, rec.Body.String())
		}
	}

	rec := doJSON(t, h, http.MethodGet, "/expenses/summary", aliceToken, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("summary status = %d, want 200", rec.Code)
	}
	var rows []db.ExpenseSummary
	if err := json.Unmarshal(rec.Body.Bytes(), &rows); err != nil {
		t.Fatalf("decode summary: %v", err)
	}
	if len(rows) != 2 {
		t.Fatalf("summary rows = %d, want 2 (%+v)", len(rows), rows)
	}
	if rows[0].Month != "2026-12" || rows[0].Category != "food" || rows[0].TotalPaise != 35050 || rows[0].Count != 2 {
		t.Fatalf("row[0] = %+v, want {2026-12 food 35050 2}", rows[0])
	}
	if rows[1].Month != "2026-11" || rows[1].Category != "travel" || rows[1].TotalPaise != 50000 || rows[1].Count != 1 {
		t.Fatalf("row[1] = %+v, want {2026-11 travel 50000 1}", rows[1])
	}
}

func TestAdminUsers(t *testing.T) {
	h := newTestMux(t)
	_, aliceOldToken := registerAndLogin(t, h, "alice@example.com", "password123")
	_, bobToken := registerAndLogin(t, h, "bob@example.com", "password123")

	if rec := doJSON(t, h, http.MethodGet, "/admin/users", "", ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauth /admin/users status = %d, want 401", rec.Code)
	}
	if rec := doJSON(t, h, http.MethodGet, "/admin/users", bobToken, ""); rec.Code != http.StatusForbidden {
		t.Fatalf("bob /admin/users status = %d, want 403", rec.Code)
	}

	if _, err := testPool.Exec(context.Background(),
		`UPDATE users SET role = 'admin' WHERE email = $1`, "alice@example.com"); err != nil {
		t.Fatalf("promote alice: %v", err)
	}

	// Old JWT still holds role=user until Alice logs in again.
	if rec := doJSON(t, h, http.MethodGet, "/admin/users", aliceOldToken, ""); rec.Code != http.StatusForbidden {
		t.Fatalf("stale token /admin/users status = %d, want 403", rec.Code)
	}

	login := doJSON(t, h, http.MethodPost, "/auth/login", "", `{"email":"alice@example.com","password":"password123"}`)
	var tokResp struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(login.Body.Bytes(), &tokResp); err != nil || tokResp.Token == "" {
		t.Fatalf("re-login failed: %s", login.Body.String())
	}

	rec := doJSON(t, h, http.MethodGet, "/admin/users", tokResp.Token, "")
	if rec.Code != http.StatusOK {
		t.Fatalf("admin /admin/users status = %d, want 200 (body: %s)", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "password_hash") {
		t.Fatalf("/admin/users leaked password_hash: %s", rec.Body.String())
	}
	var users []db.User
	if err := json.Unmarshal(rec.Body.Bytes(), &users); err != nil {
		t.Fatalf("decode users: %v", err)
	}
	if len(users) != 2 {
		t.Fatalf("got %d users, want 2", len(users))
	}
}
