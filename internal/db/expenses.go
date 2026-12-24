package db

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

var ErrInvalidID = errors.New("invalid id format")

type Expense struct {
	ID          string    `json:"id"`
	UserID      string    `json:"user_id"`
	AmountPaise int64     `json:"amount_paise"`
	Category    string    `json:"category"`
	Note        string    `json:"note"`
	SpentOn     string    `json:"spent_on"`
	CreatedAt   time.Time `json:"created_at"`
}

type ExpenseSummary struct {
	Month      string `json:"month"`
	Category   string `json:"category"`
	TotalPaise int64  `json:"total_paise"`
	Count      int64  `json:"count"`
}

func isInvalidUUID(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "22P02"
}

func (s *Store) CreateExpense(ctx context.Context, userID string, amountPaise int64, category, note, spentOn string) (Expense, error) {
	var e Expense
	err := s.Pool.QueryRow(ctx,
		`INSERT INTO expenses (user_id, amount_paise, category, note, spent_on)
		 VALUES ($1, $2, $3, $4, $5)
		 RETURNING id, user_id, amount_paise, category, note, spent_on::text, created_at`,
		userID, amountPaise, category, note, spentOn,
	).Scan(&e.ID, &e.UserID, &e.AmountPaise, &e.Category, &e.Note, &e.SpentOn, &e.CreatedAt)
	if err != nil {
		return Expense{}, err
	}
	return e, nil
}

func (s *Store) ListExpenses(ctx context.Context, userID string) ([]Expense, error) {
	rows, err := s.Pool.Query(ctx,
		`SELECT id, user_id, amount_paise, category, note, spent_on::text, created_at
		 FROM expenses
		 WHERE user_id = $1
		 ORDER BY spent_on DESC, created_at DESC`,
		userID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	expenses := []Expense{}
	for rows.Next() {
		var e Expense
		if err := rows.Scan(&e.ID, &e.UserID, &e.AmountPaise, &e.Category, &e.Note, &e.SpentOn, &e.CreatedAt); err != nil {
			return nil, err
		}
		expenses = append(expenses, e)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return expenses, nil
}

func (s *Store) GetExpenseByID(ctx context.Context, id, userID string) (Expense, error) {
	var e Expense
	err := s.Pool.QueryRow(ctx,
		`SELECT id, user_id, amount_paise, category, note, spent_on::text, created_at
		 FROM expenses
		 WHERE id = $1 AND user_id = $2`,
		id, userID,
	).Scan(&e.ID, &e.UserID, &e.AmountPaise, &e.Category, &e.Note, &e.SpentOn, &e.CreatedAt)
	if isInvalidUUID(err) {
		return Expense{}, ErrInvalidID
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return Expense{}, ErrNotFound
	}
	if err != nil {
		return Expense{}, err
	}
	return e, nil
}

func (s *Store) UpdateExpense(ctx context.Context, id, userID string, amountPaise int64, category, note, spentOn string) (Expense, error) {
	var e Expense
	err := s.Pool.QueryRow(ctx,
		`UPDATE expenses
		 SET amount_paise = $3, category = $4, note = $5, spent_on = $6
		 WHERE id = $1 AND user_id = $2
		 RETURNING id, user_id, amount_paise, category, note, spent_on::text, created_at`,
		id, userID, amountPaise, category, note, spentOn,
	).Scan(&e.ID, &e.UserID, &e.AmountPaise, &e.Category, &e.Note, &e.SpentOn, &e.CreatedAt)
	if isInvalidUUID(err) {
		return Expense{}, ErrInvalidID
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return Expense{}, ErrNotFound
	}
	if err != nil {
		return Expense{}, err
	}
	return e, nil
}

func (s *Store) DeleteExpense(ctx context.Context, id, userID string) error {
	tag, err := s.Pool.Exec(ctx,
		`DELETE FROM expenses
		 WHERE id = $1 AND user_id = $2`,
		id, userID,
	)
	if isInvalidUUID(err) {
		return ErrInvalidID
	}
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) GetExpenseSummary(ctx context.Context, userID string) ([]ExpenseSummary, error) {
	rows, err := s.Pool.Query(ctx,
		`SELECT
			TO_CHAR(spent_on, 'YYYY-MM') AS month,
			category,
			SUM(amount_paise)::bigint AS total_paise,
			COUNT(*)::bigint AS count
		 FROM expenses
		 WHERE user_id = $1
		 GROUP BY month, category
		 ORDER BY month DESC, category ASC`,
		userID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	summary := []ExpenseSummary{}
	for rows.Next() {
		var row ExpenseSummary
		if err := rows.Scan(&row.Month, &row.Category, &row.TotalPaise, &row.Count); err != nil {
			return nil, err
		}
		summary = append(summary, row)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return summary, nil
}
