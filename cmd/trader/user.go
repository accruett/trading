package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/mail"
	"os"
	"strings"
	"text/tabwriter"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/term"

	"github.com/accruett/trading/internal/config"
	"github.com/accruett/trading/internal/db"
	"github.com/accruett/trading/internal/user/auth"
)

const userUsage = `usage: trader user <command> [flags]
  create        --email E [--name N]
  set-password  --email E
  disable       --email E
  enable        --email E
  list`

// minPasswordLen is the minimum password length in characters (runes).
const minPasswordLen = 12

// pgUniqueViolation is the Postgres SQLSTATE for a UNIQUE constraint failure.
const pgUniqueViolation = "23505"

// runUser manages user accounts. Passwords are only ever read from the
// terminal, never from flags, so they don't end up in shell history or ps.
func runUser(ctx context.Context, cfg config.Trader, log *slog.Logger, args []string) error {
	if len(args) == 0 {
		return errors.New(userUsage)
	}

	pool, err := db.Connect(ctx, cfg.DB, "trader-cli")
	if err != nil {
		return err
	}
	defer pool.Close()
	// A pending migration gives a clear error instead of "relation users does not exist".
	if err := db.CheckSchema(ctx, cfg.DB.URL); err != nil {
		return err
	}

	err = runUserCommand(ctx, pool, log, args)
	if errors.Is(err, errHelpShown) {
		return nil
	}
	return err
}

func runUserCommand(ctx context.Context, pool *pgxpool.Pool, log *slog.Logger, args []string) error {
	switch args[0] {
	case "create":
		return userCreate(ctx, db.New(pool), log, args[1:])
	case "set-password":
		return userSetPassword(ctx, pool, log, args[1:])
	case "disable":
		return userSetDisabled(ctx, pool, log, args[1:], true)
	case "enable":
		return userSetDisabled(ctx, pool, log, args[1:], false)
	case "list":
		if len(args) > 1 {
			return fmt.Errorf("unexpected arguments: %v\n%s", args[1:], userUsage)
		}
		return userList(ctx, db.New(pool))
	default:
		return fmt.Errorf("unknown user command %q\n%s", args[0], userUsage)
	}
}

// userCreate adds a user: trader user create --email E [--name N].
func userCreate(ctx context.Context, q *db.Queries, log *slog.Logger, args []string) error {
	fs := flag.NewFlagSet("user create", flag.ContinueOnError)
	email := fs.String("email", "", "user email (required)")
	name := fs.String("name", "", "display name")
	if err := parseFlags(fs, args); err != nil {
		return err
	}

	addr, err := normalizeEmail(*email)
	if err != nil {
		return err
	}
	pw, err := readNewPassword()
	if err != nil {
		return err
	}
	hash, err := auth.HashPassword(pw)
	if err != nil {
		return fmt.Errorf("hash password: %w", err)
	}

	id, err := q.CreateUser(ctx, db.CreateUserParams{
		Email:        addr,
		Name:         strings.TrimSpace(*name),
		PasswordHash: hash,
	})
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == pgUniqueViolation {
			return fmt.Errorf("user %s already exists", addr)
		}
		return fmt.Errorf("create user: %w", err)
	}
	log.Info("user created", "id", id, "email", addr)
	return nil
}

// userSetPassword replaces a user's password and logs out all their sessions:
// trader user set-password --email E.
func userSetPassword(ctx context.Context, pool *pgxpool.Pool, log *slog.Logger, args []string) error {
	u, err := userFromEmailFlag(ctx, db.New(pool), "user set-password", args)
	if err != nil {
		return err
	}

	// Read and hash before opening the transaction, so it isn't held open
	// while the user types.
	pw, err := readNewPassword()
	if err != nil {
		return err
	}
	hash, err := auth.HashPassword(pw)
	if err != nil {
		return fmt.Errorf("hash password: %w", err)
	}

	// One transaction: if deleting sessions failed after the password
	// changed, an attacker's existing session would survive the reset.
	err = pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		q := db.New(tx)
		if err := q.SetUserPassword(ctx, db.SetUserPasswordParams{ID: u.ID, PasswordHash: hash}); err != nil {
			return fmt.Errorf("set password: %w", err)
		}
		if err := q.DeleteUserSessionsForUser(ctx, u.ID); err != nil {
			return fmt.Errorf("delete sessions: %w", err)
		}
		return nil
	})
	if err != nil {
		return err
	}
	log.Info("password updated; all sessions logged out", "id", u.ID, "email", u.Email)
	return nil
}

// userSetDisabled disables (and logs out) or re-enables a user:
// trader user disable|enable --email E.
func userSetDisabled(ctx context.Context, pool *pgxpool.Pool, log *slog.Logger, args []string, disabled bool) error {
	cmd := "user enable"
	if disabled {
		cmd = "user disable"
	}
	u, err := userFromEmailFlag(ctx, db.New(pool), cmd, args)
	if err != nil {
		return err
	}

	err = pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		q := db.New(tx)
		if err := q.SetUserDisabled(ctx, db.SetUserDisabledParams{Disabled: disabled, ID: u.ID}); err != nil {
			return fmt.Errorf("set disabled: %w", err)
		}
		if !disabled {
			return nil
		}
		if err := q.DeleteUserSessionsForUser(ctx, u.ID); err != nil {
			return fmt.Errorf("delete sessions: %w", err)
		}
		return nil
	})
	if err != nil {
		return err
	}
	log.Info("user updated", "id", u.ID, "email", u.Email, "disabled", disabled)
	return nil
}

// userList prints every user. The password hash is not selected at all.
func userList(ctx context.Context, q *db.Queries) error {
	users, err := q.ListUsers(ctx)
	if err != nil {
		return fmt.Errorf("list users: %w", err)
	}
	w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "ID\tEMAIL\tNAME\tDISABLED AT (IST)")
	for _, u := range users {
		disabled := "-"
		if u.DisabledAt != nil {
			disabled = u.DisabledAt.In(config.IST).Format(time.DateTime)
		}
		fmt.Fprintf(w, "%d\t%s\t%s\t%s\n", u.ID, u.Email, u.Name, disabled)
	}
	return w.Flush()
}

// userFromEmailFlag parses a lone --email flag and looks the user up.
func userFromEmailFlag(ctx context.Context, q *db.Queries, name string, args []string) (db.User, error) {
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	email := fs.String("email", "", "user email (required)")
	if err := parseFlags(fs, args); err != nil {
		return db.User{}, err
	}
	addr, err := normalizeEmail(*email)
	if err != nil {
		return db.User{}, err
	}
	u, err := q.GetUserByEmail(ctx, addr)
	if errors.Is(err, pgx.ErrNoRows) {
		return db.User{}, fmt.Errorf("no user with email %s", addr)
	}
	if err != nil {
		return db.User{}, fmt.Errorf("get user: %w", err)
	}
	return u, nil
}

// errHelpShown means -h was given and usage was printed; the caller exits 0.
var errHelpShown = errors.New("help shown")

// parseFlags parses args and rejects leftover positional arguments, which
// usually mean a mistyped flag.
func parseFlags(fs *flag.FlagSet, args []string) error {
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return errHelpShown
		}
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("unexpected arguments: %v\n%s", fs.Args(), userUsage)
	}
	return nil
}

// normalizeEmail trims and lowercases s and requires a bare address:
// mail.ParseAddress also accepts "Bob <bob@x.com>", which we reject.
func normalizeEmail(s string) (string, error) {
	e := strings.ToLower(strings.TrimSpace(s))
	if e == "" {
		return "", errors.New("--email is required")
	}
	addr, err := mail.ParseAddress(e)
	if err != nil || addr.Address != e {
		return "", fmt.Errorf("invalid email %q", s)
	}
	return e, nil
}

// readNewPassword prompts twice on the terminal (no echo) and checks length.
// Prompts go to stderr so stdout stays clean.
func readNewPassword() (string, error) {
	fd := int(os.Stdin.Fd())
	if !term.IsTerminal(fd) {
		return "", errors.New("password must be entered on a terminal")
	}

	pw, err := promptPassword(fd, "Password: ")
	if err != nil {
		return "", err
	}
	if n := utf8.RuneCountInString(pw); n < minPasswordLen {
		return "", fmt.Errorf("password must be at least %d characters", minPasswordLen)
	}
	if len(pw) > auth.MaxPasswordLen {
		return "", fmt.Errorf("password must be at most %d bytes", auth.MaxPasswordLen)
	}

	again, err := promptPassword(fd, "Repeat password: ")
	if err != nil {
		return "", err
	}
	if pw != again {
		return "", errors.New("passwords do not match")
	}
	return pw, nil
}

func promptPassword(fd int, prompt string) (string, error) {
	fmt.Fprint(os.Stderr, prompt)
	b, err := term.ReadPassword(fd)
	fmt.Fprintln(os.Stderr) // ReadPassword swallows the Enter key's newline
	if err != nil {
		return "", fmt.Errorf("read password: %w", err)
	}
	return string(b), nil
}
