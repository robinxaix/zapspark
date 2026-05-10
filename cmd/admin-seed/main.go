// Package main provides a seed tool for creating the first admin API key.
//
// Usage:
//
//	go run ./cmd/admin-seed/ --db="postgres://user:pass@localhost:5432/zapspark"
//
// Environment variables:
//
//	DATABASE_URL — PostgreSQL connection string
//	ADMIN_KEY_NAME — name for the admin key (default: "default-admin")
package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"flag"
	"fmt"
	"log"
	"os"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
)

func main() {
	dbURL := flag.String("db", "", "PostgreSQL database URL")
	keyName := flag.String("name", "", "Admin key name")
	flag.Parse()

	if *dbURL == "" {
		*dbURL = os.Getenv("DATABASE_URL")
	}
	if *dbURL == "" {
		log.Fatal("DATABASE_URL or --db is required")
	}
	if *keyName == "" {
		*keyName = os.Getenv("ADMIN_KEY_NAME")
	}
	if *keyName == "" {
		*keyName = "default-admin"
	}

	ctx := context.Background()
	pool, err := pgxpool.New(ctx, *dbURL)
	if err != nil {
		log.Fatalf("Failed to connect to database: %v", err)
	}
	defer pool.Close()

	if err := pool.Ping(ctx); err != nil {
		log.Fatalf("Database ping failed: %v", err)
	}

	// Step 1: Create default admin team if not exists
	var teamID string
	err = pool.QueryRow(ctx,
		`SELECT id FROM teams WHERE name = 'Admin' LIMIT 1`,
	).Scan(&teamID)

	if err != nil {
		// Team doesn't exist, create it
		teamID = uuid.New().String()
		_, err = pool.Exec(ctx,
			`INSERT INTO teams (id, name, plan, credits_balance, created_at, updated_at)
			 VALUES ($1, 'Admin', 'enterprise', 999999, NOW(), NOW())`,
			teamID,
		)
		if err != nil {
			log.Fatalf("Failed to create admin team: %v", err)
		}
		log.Println("Created admin team with ID:", teamID)
	} else {
		log.Println("Using existing admin team:", teamID)
	}

	// Step 2: Generate a unique API key
	fullKey := "zf_" + uuid.New().String()

	// Step 3: Hash the key
	hash := sha256.Sum256([]byte(fullKey))
	keyHash := hex.EncodeToString(hash[:])

	// Step 4: Insert API key with admin role
	keyID := uuid.New().String()
	_, err = pool.Exec(ctx,
		`INSERT INTO api_keys (id, team_id, name, key_hash, role, created_at)
		 VALUES ($1, $2, $3, $4, 'admin', NOW())
		 ON CONFLICT (key_hash) DO NOTHING`,
		keyID, teamID, *keyName, keyHash,
	)
	if err != nil {
		log.Fatalf("Failed to create admin key: %v", err)
	}

	// Step 5: Print the key
	fmt.Println()
	fmt.Println("========================================")
	fmt.Println("  ZapSpark Admin API Key")
	fmt.Println("========================================")
	fmt.Println()
	fmt.Printf("  Key: %s\n", fullKey)
	fmt.Println()
	fmt.Println("  Use this in Authorization header:")
	fmt.Printf("  Authorization: Bearer %s\n", fullKey)
	fmt.Println()
	fmt.Println("  Or as x-api-key header:")
	fmt.Printf("  x-api-key: %s\n", fullKey)
	fmt.Println()
	fmt.Println("  ⚠️  Save this key now — it cannot be recovered!")
	fmt.Println("========================================")
}