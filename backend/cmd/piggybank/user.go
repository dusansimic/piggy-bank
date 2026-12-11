package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"golang.org/x/term"

	"github.com/dusansimic/piggy-bank/backend/internal/auth"
	"github.com/dusansimic/piggy-bank/backend/internal/config"
	"github.com/dusansimic/piggy-bank/backend/internal/db"
	"github.com/dusansimic/piggy-bank/backend/internal/db/sqlc"
	"github.com/dusansimic/piggy-bank/backend/internal/oauth"
	"github.com/dusansimic/piggy-bank/backend/internal/service"
)

const userUsage = `usage: piggybank user <command> [flags]

commands:
  create --username X [--admin] [--timezone <IANA>] [--no-password] [--oauth provider:email]
         Create a user. The password is read from stdin (hidden on a terminal, one line when piped).
  passwd --username X
         Set a new password (read from stdin). All sessions of the user are deleted.
  link   --username X --oauth provider:email
         Invite an OAuth identity: the user can log in with that provider when the
         provider reports the email as verified.
  list   List users.

uses $DATABASE_URL
`

var usernameRE = regexp.MustCompile(`^[A-Za-z0-9._-]{2,64}$`)

func user(args []string) error {
	if len(args) == 0 {
		fmt.Fprint(os.Stderr, userUsage)
		return errors.New("missing user command")
	}
	cmd, rest := args[0], args[1:]
	switch cmd {
	case "create":
		return userCreate(rest)
	case "passwd":
		return userPasswd(rest)
	case "link":
		return userLink(rest)
	case "list":
		return userList(rest)
	case "-h", "--help", "help":
		fmt.Print(userUsage)
		return nil
	default:
		return fmt.Errorf("unknown user command %q\n\n%s", cmd, userUsage)
	}
}

func userCreate(args []string) error {
	fs := flag.NewFlagSet("user create", flag.ContinueOnError)
	username := fs.String("username", "", "username (required)")
	admin := fs.Bool("admin", false, "give the admin role")
	tz := fs.String("timezone", "", "IANA time zone (default: $TZ, then the system zone, then UTC)")
	noPassword := fs.Bool("no-password", false, "create an OAuth-only user (no password)")
	oauthSpec := fs.String("oauth", "", "invite an OAuth identity: provider:email")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if !usernameRE.MatchString(*username) {
		return errors.New("--username is required: 2 to 64 characters from A-Z a-z 0-9 . _ -")
	}
	zone := *tz
	if zone == "" {
		zone = defaultTimezone()
	}
	if err := service.ValidateTimezone(zone); err != nil {
		return fmt.Errorf("--timezone %q: %w", zone, err)
	}
	var invite *invite
	if *oauthSpec != "" {
		var err error
		if invite, err = parseInvite(*oauthSpec); err != nil {
			return err
		}
	}

	var hash pgtype.Text
	if !*noPassword {
		pw, err := readNewPassword()
		if err != nil {
			return err
		}
		h, err := auth.HashPassword(pw)
		if err != nil {
			return err
		}
		hash = pgtype.Text{String: h, Valid: true}
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	store, err := openStore(ctx)
	if err != nil {
		return err
	}
	defer store.Close()

	role := sqlc.UserRoleUser
	if *admin {
		role = sqlc.UserRoleAdmin
	}
	id, err := uuid.NewV7()
	if err != nil {
		return err
	}
	err = store.InTx(ctx, func(q *sqlc.Queries) error {
		if _, err := q.CreateUser(ctx, sqlc.CreateUserParams{
			ID: id, Username: *username, PasswordHash: hash, Role: role, Timezone: zone, WeekStart: 1,
		}); err != nil {
			return err
		}
		if invite != nil {
			return createInvite(ctx, q, id, invite)
		}
		return nil
	})
	if err != nil {
		return friendlyDBError(err, *username)
	}
	fmt.Printf("created user %s (%s, %s)\n", *username, role, zone)
	if *noPassword && invite == nil {
		fmt.Fprintln(os.Stderr, "note: the user has no password and no OAuth invite; add one with `user passwd` or `user link`")
	}
	return nil
}

func userPasswd(args []string) error {
	fs := flag.NewFlagSet("user passwd", flag.ContinueOnError)
	username := fs.String("username", "", "username (required)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *username == "" {
		return errors.New("--username is required")
	}
	pw, err := readNewPassword()
	if err != nil {
		return err
	}
	hash, err := auth.HashPassword(pw)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	store, err := openStore(ctx)
	if err != nil {
		return err
	}
	defer store.Close()

	err = store.InTx(ctx, func(q *sqlc.Queries) error {
		u, err := q.GetUserByUsername(ctx, *username)
		if err != nil {
			return err
		}
		if _, err := q.SetUserPassword(ctx, sqlc.SetUserPasswordParams{ID: u.ID, PasswordHash: pgtype.Text{String: hash, Valid: true}}); err != nil {
			return err
		}
		_, err = q.DeleteSessionsByUser(ctx, u.ID) // a password reset logs the user out everywhere
		return err
	})
	if err != nil {
		return friendlyDBError(err, *username)
	}
	fmt.Printf("password of %s changed; all sessions deleted\n", *username)
	return nil
}

func userLink(args []string) error {
	fs := flag.NewFlagSet("user link", flag.ContinueOnError)
	username := fs.String("username", "", "username (required)")
	oauthSpec := fs.String("oauth", "", "OAuth identity to invite: provider:email (required)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *username == "" || *oauthSpec == "" {
		return errors.New("--username and --oauth are required")
	}
	inv, err := parseInvite(*oauthSpec)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	store, err := openStore(ctx)
	if err != nil {
		return err
	}
	defer store.Close()

	err = store.InTx(ctx, func(q *sqlc.Queries) error {
		u, err := q.GetUserByUsername(ctx, *username)
		if err != nil {
			return err
		}
		return createInvite(ctx, q, u.ID, inv)
	})
	if err != nil {
		return friendlyDBError(err, *username)
	}
	fmt.Printf("invited %s for %s (log in with %s; the email must be verified there)\n", inv.email, *username, inv.provider)
	return nil
}

func userList(args []string) error {
	fs := flag.NewFlagSet("user list", flag.ContinueOnError)
	if err := fs.Parse(args); err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	store, err := openStore(ctx)
	if err != nil {
		return err
	}
	defer store.Close()
	return printUsers(ctx, store, os.Stdout)
}

func printUsers(ctx context.Context, store *db.Store, out io.Writer) error {
	users, err := store.ListUsers(ctx)
	if err != nil {
		return err
	}
	tw := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "USERNAME\tROLE\tTIMEZONE\tPASSWORD\tIDENTITIES")
	for _, u := range users {
		ids, err := store.ListIdentitiesByUser(ctx, u.ID)
		if err != nil {
			return err
		}
		var parts []string
		for _, i := range ids {
			state := "invited"
			if i.ProviderUserID.Valid {
				state = "linked"
			}
			parts = append(parts, fmt.Sprintf("%s:%s(%s)", i.Provider, i.Email.String, state))
		}
		pw := "no"
		if u.PasswordHash.Valid {
			pw = "yes"
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", u.Username, u.Role, u.Timezone, pw, strings.Join(parts, " "))
	}
	return tw.Flush()
}

type invite struct{ provider, email string }

// parseInvite parses "provider:email".
func parseInvite(spec string) (*invite, error) {
	provider, email, ok := strings.Cut(spec, ":")
	provider = strings.ToLower(strings.TrimSpace(provider))
	email = oauth.NormalizeEmail(email)
	if !ok || provider == "" || !strings.Contains(email, "@") {
		return nil, fmt.Errorf("--oauth %q: use provider:email, for example google:me@example.com", spec)
	}
	if !config.ValidProviderName(provider) {
		return nil, fmt.Errorf("--oauth: invalid provider name %q (use the name from OAUTH_<NAME>_CLIENT_ID, lower-case)", provider)
	}
	return &invite{provider: provider, email: email}, nil
}

// createInvite adds an identity without provider_user_id. It is filled on the first verified login.
func createInvite(ctx context.Context, q *sqlc.Queries, userID uuid.UUID, inv *invite) error {
	id, err := uuid.NewV7()
	if err != nil {
		return err
	}
	_, err = q.CreateIdentity(ctx, sqlc.CreateIdentityParams{
		ID: id, UserID: userID, Provider: inv.provider, Email: pgtype.Text{String: inv.email, Valid: true},
	})
	return err
}

func friendlyDBError(err error, username string) error {
	if pgErr, ok := errors.AsType[*pgconn.PgError](err); ok && pgErr.Code == "23505" {
		return fmt.Errorf("already exists (username %q, or this provider/email invite): %s", username, pgErr.ConstraintName)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("user %q not found", username)
	}
	return err
}

// readNewPassword reads a password from stdin. On a terminal it asks twice without echo.
// When stdin is piped it reads one line.
func readNewPassword() (string, error) {
	fd := int(os.Stdin.Fd())
	var pw string
	if term.IsTerminal(fd) {
		fmt.Fprint(os.Stderr, "Password: ")
		a, err := term.ReadPassword(fd)
		fmt.Fprintln(os.Stderr)
		if err != nil {
			return "", err
		}
		fmt.Fprint(os.Stderr, "Repeat password: ")
		b, err := term.ReadPassword(fd)
		fmt.Fprintln(os.Stderr)
		if err != nil {
			return "", err
		}
		if string(a) != string(b) {
			return "", errors.New("passwords do not match")
		}
		pw = string(a)
	} else {
		line, err := bufio.NewReader(os.Stdin).ReadString('\n')
		if err != nil && (!errors.Is(err, io.EOF) || line == "") {
			return "", fmt.Errorf("read password from stdin: %w", err)
		}
		pw = strings.TrimRight(line, "\r\n")
	}
	if err := auth.ValidatePassword(pw); err != nil {
		return "", err
	}
	return pw, nil
}

// defaultTimezone returns $TZ when valid, else the system zone (from /etc/localtime), else UTC.
func defaultTimezone() string {
	if tz := os.Getenv("TZ"); tz != "" && service.ValidateTimezone(strings.TrimPrefix(tz, ":")) == nil {
		return strings.TrimPrefix(tz, ":")
	}
	if target, err := filepath.EvalSymlinks("/etc/localtime"); err == nil {
		if _, name, ok := strings.Cut(target, "zoneinfo/"); ok && service.ValidateTimezone(name) == nil {
			return name
		}
	}
	if name := time.Local.String(); name != "Local" && service.ValidateTimezone(name) == nil {
		return name
	}
	return "UTC"
}
