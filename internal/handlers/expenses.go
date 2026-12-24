package handlers

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/Prakhar7861/expense-api/internal/db"
	"github.com/Prakhar7861/expense-api/internal/middleware"
)

type ExpenseHandler struct {
	Store *db.Store
}

type expenseRequest struct {
	AmountPaise int64  `json:"amount_paise"`
	Category    string `json:"category"`
	Note        string `json:"note"`
	SpentOn     string `json:"spent_on"`
}

func validateExpenseRequest(req expenseRequest) (expenseRequest, string) {
	req.Category = strings.TrimSpace(req.Category)
	req.Note = strings.TrimSpace(req.Note)
	req.SpentOn = strings.TrimSpace(req.SpentOn)

	if req.AmountPaise <= 0 {
		return req, "amount_paise must be greater than 0"
	}
	if req.Category == "" {
		return req, "category is required"
	}
	if _, err := time.Parse("2006-01-02", req.SpentOn); err != nil {
		return req, "spent_on must be in YYYY-MM-DD format"
	}
	return req, ""
}

func (h *ExpenseHandler) Create(w http.ResponseWriter, r *http.Request) {
	userID, ok := middleware.UserIDFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	var req expenseRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}

	req, errMsg := validateExpenseRequest(req)
	if errMsg != "" {
		writeError(w, http.StatusBadRequest, errMsg)
		return
	}

	expense, err := h.Store.CreateExpense(r.Context(), userID, req.AmountPaise, req.Category, req.Note, req.SpentOn)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not create expense")
		return
	}

	writeJSON(w, http.StatusCreated, expense)
}

func (h *ExpenseHandler) List(w http.ResponseWriter, r *http.Request) {
	userID, ok := middleware.UserIDFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	expenses, err := h.Store.ListExpenses(r.Context(), userID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not list expenses")
		return
	}

	writeJSON(w, http.StatusOK, expenses)
}

func (h *ExpenseHandler) Get(w http.ResponseWriter, r *http.Request) {
	userID, ok := middleware.UserIDFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	id := r.PathValue("id")
	expense, err := h.Store.GetExpenseByID(r.Context(), id, userID)
	if errors.Is(err, db.ErrInvalidID) {
		writeError(w, http.StatusBadRequest, "invalid expense id")
		return
	}
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "expense not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not fetch expense")
		return
	}

	writeJSON(w, http.StatusOK, expense)
}

func (h *ExpenseHandler) Update(w http.ResponseWriter, r *http.Request) {
	userID, ok := middleware.UserIDFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	var req expenseRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body")
		return
	}

	req, errMsg := validateExpenseRequest(req)
	if errMsg != "" {
		writeError(w, http.StatusBadRequest, errMsg)
		return
	}

	id := r.PathValue("id")
	expense, err := h.Store.UpdateExpense(r.Context(), id, userID, req.AmountPaise, req.Category, req.Note, req.SpentOn)
	if errors.Is(err, db.ErrInvalidID) {
		writeError(w, http.StatusBadRequest, "invalid expense id")
		return
	}
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "expense not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not update expense")
		return
	}

	writeJSON(w, http.StatusOK, expense)
}

func (h *ExpenseHandler) Delete(w http.ResponseWriter, r *http.Request) {
	userID, ok := middleware.UserIDFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	id := r.PathValue("id")
	err := h.Store.DeleteExpense(r.Context(), id, userID)
	if errors.Is(err, db.ErrInvalidID) {
		writeError(w, http.StatusBadRequest, "invalid expense id")
		return
	}
	if errors.Is(err, db.ErrNotFound) {
		writeError(w, http.StatusNotFound, "expense not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not delete expense")
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

func (h *ExpenseHandler) Summary(w http.ResponseWriter, r *http.Request) {
	userID, ok := middleware.UserIDFromContext(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}

	summary, err := h.Store.GetExpenseSummary(r.Context(), userID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not fetch summary")
		return
	}

	writeJSON(w, http.StatusOK, summary)
}
