package main

import (
	"context"
	"flag"
	"fmt"
	"log"

	"github.com/hdmavani/MailService/internal/auth"
	"github.com/hdmavani/MailService/internal/config"
	"github.com/hdmavani/MailService/internal/db"
	"github.com/hdmavani/MailService/internal/user"
)

func main() {
	configPath := flag.String("config", "configs/maild.yaml", "Path to config file")
	username := flag.String("username", "admin", "Admin username")
	password := flag.String("password", "", "Admin password")
	email := flag.String("email", "", "Admin email (optional)")
	resetTwoFactor := flag.Bool("reset-two-factor", false,
		"Turn off two-step sign-in for the existing account -username (lost phone and recovery codes)")
	flag.Parse()

	name := user.NormalizeUsername(*username)
	if *resetTwoFactor {
		turnOffTwoFactor(*configPath, name)
		return
	}

	if *password == "" {
		log.Fatal("password is required")
	}

	for _, err := range []error{
		user.ValidateUsername(name),
		user.ValidateEmail(*email),
		user.ValidatePassword(*password),
	} {
		if err != nil {
			log.Fatal(err)
		}
	}

	// Load configuration
	cfg, err := config.Load(*configPath)
	if err != nil {
		log.Fatalf("Failed to load config: %v", err)
	}

	// Initialize database
	database, err := db.New(cfg.Database.Type, cfg.Database.DSN)
	if err != nil {
		log.Fatalf("failed to initialize database: %v", err)
	}
	defer database.Close()

	ctx := context.Background()

	// Initialize repository
	userRepo := user.NewRepository(database)

	// Check if user exists
	_, err = userRepo.GetByUsername(ctx, name)
	if err == nil {
		log.Fatalf("User '%s' already exists", name)
	} else if err != user.ErrUserNotFound {
		log.Fatalf("Failed to check user existence: %v", err)
	}

	// Hash password
	hashedPassword, err := auth.HashPassword(*password)
	if err != nil {
		log.Fatalf("Failed to hash password: %v", err)
	}

	// Create the operator account
	u := &user.User{
		Username:     name,
		Email:        *email,
		PasswordHash: hashedPassword,
		Role:         user.RoleAdmin,
		Status:       user.StatusActive,
	}
	if err := userRepo.Create(ctx, u); err != nil {
		log.Fatalf("Failed to create user: %v", err)
	}

	fmt.Printf("User created successfully!\nID: %s\nUsername: %s\nRole: %s\n", u.ID, u.Username, u.Role)
}

// turnOffTwoFactor lets someone back into an account whose authenticator
// app and recovery codes are both gone; whoever can run this on the server
// can already read the database
func turnOffTwoFactor(configPath, name string) {
	cfg, err := config.Load(configPath)
	if err != nil {
		log.Fatalf("Failed to load config: %v", err)
	}
	database, err := db.New(cfg.Database.Type, cfg.Database.DSN)
	if err != nil {
		log.Fatalf("failed to initialize database: %v", err)
	}
	defer database.Close()

	ctx := context.Background()
	userRepo := user.NewRepository(database)
	u, err := userRepo.GetByUsername(ctx, name)
	if err != nil {
		log.Fatalf("No account '%s': %v", name, err)
	}
	if err := userRepo.DisableTOTP(ctx, u.ID); err != nil {
		log.Fatalf("Failed to turn off two-step sign-in: %v", err)
	}
	fmt.Printf("Two-step sign-in is off for %s. They sign in with their password and can turn it on again in Settings.\n", u.Username)
}
