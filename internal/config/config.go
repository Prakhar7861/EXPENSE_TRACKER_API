package config

import (
	"fmt"
	"net/url"
	"os"

	"github.com/joho/godotenv"
)

type Config struct {
	Port        string
	DatabaseURL string
	JWTSecret   string
}

func Load() (*Config, error) {
	_ = godotenv.Load()

	user := os.Getenv("POSTGRES_USER")
	pass := os.Getenv("POSTGRES_PASSWORD")
	dbName := os.Getenv("POSTGRES_DB")
	jwtSecret := os.Getenv("JWT_SECRET")

	if user == "" || pass == "" || dbName == "" || jwtSecret == "" {
		return nil, fmt.Errorf("missing required env vars: POSTGRES_USER, POSTGRES_PASSWORD, POSTGRES_DB, JWT_SECRET")
	}

	host := os.Getenv("DB_HOST")
	if host == "" {
		host = "localhost"
	}

	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}

	u := &url.URL{
		Scheme:   "postgres",
		User:     url.UserPassword(user, pass),
		Host:     host + ":5432",
		Path:     dbName,
		RawQuery: "sslmode=disable",
	}

	return &Config{
		Port:        port,
		DatabaseURL: u.String(),
		JWTSecret:   jwtSecret,
	}, nil
}
