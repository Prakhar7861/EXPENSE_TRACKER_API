package handlers

import (
	"net/http"

	"github.com/Prakhar7861/expense-api/internal/db"
)

type AdminHandler struct {
	Store *db.Store
}

func (h *AdminHandler) ListUsers(w http.ResponseWriter, r *http.Request) {
	users, err := h.Store.ListUsers(r.Context())
	if err != nil {
		writeError(w, http.StatusInternalServerError, "could not list users")
		return
	}

	writeJSON(w, http.StatusOK, users)
}
