package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

type database struct {
	env []string
}

func newDatabase(rawURL string) (database, error) {
	invalid := errors.New("AGENTDOCK_DATABASE_URL must be a PostgreSQL URL with a host, user and database")
	u, err := url.Parse(rawURL)
	if err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") ||
		u.Hostname() == "" || u.User.Username() == "" || u.Fragment != "" {
		return database{}, invalid
	}
	name := strings.TrimPrefix(u.Path, "/")
	if name == "" || strings.ContainsAny(name, "/=\x00") {
		return database{}, invalid
	}
	port := u.Port()
	if port == "" {
		port = "5432"
	}
	if number, err := strconv.ParseUint(port, 10, 16); err != nil || number == 0 {
		return database{}, invalid
	}

	query, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return database{}, invalid
	}
	sslMode := "verify-full"
	if len(query) != 0 {
		if len(query) != 1 || len(query["sslmode"]) != 1 {
			return database{}, invalid
		}
		sslMode = query.Get("sslmode")
		switch sslMode {
		case "disable", "require", "verify-ca", "verify-full":
		default:
			return database{}, invalid
		}
	}
	password, _ := u.User.Password()
	for _, value := range []string{u.Hostname(), u.User.Username(), password} {
		if strings.ContainsRune(value, 0) {
			return database{}, invalid
		}
	}
	return database{env: []string{
		"PGHOST=" + u.Hostname(),
		"PGPORT=" + port,
		"PGUSER=" + u.User.Username(),
		"PGPASSWORD=" + password,
		"PGDATABASE=" + name,
		"PGSSLMODE=" + sslMode,
		"PGPASSFILE=/dev/null",
	}}, nil
}

func (db database) PingContext(ctx context.Context) error {
	return db.run(ctx, strings.NewReader("SELECT 1;"), false)
}

func (db database) Migrate(ctx context.Context) error {
	dir := os.Getenv("AGENTDOCK_MIGRATIONS_DIR")
	if dir == "" {
		dir = "migrations"
	}
	script, err := migrationScript(dir)
	if err != nil {
		return err
	}
	return db.run(ctx, strings.NewReader(script), true)
}

func (db database) run(ctx context.Context, input io.Reader, reportSQL bool) error {
	cmd := db.command(ctx)
	cmd.Stdin = input
	if reportSQL {
		cmd.Stderr = os.Stderr
	}
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("PostgreSQL client failed: %w", err)
	}
	return nil
}

var migrationName = regexp.MustCompile(`^([0-9]{4})_[a-z0-9_]+\.sql$`)

func migrationScript(dir string) (string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", fmt.Errorf("read migrations: %w", err)
	}
	var script strings.Builder
	script.WriteString(`BEGIN;
SELECT pg_catalog.pg_advisory_xact_lock(1835295941);
CREATE SCHEMA IF NOT EXISTS agentdock;
CREATE TABLE IF NOT EXISTS agentdock.schema_migrations (
    version text PRIMARY KEY,
    checksum text NOT NULL,
    applied_at timestamptz NOT NULL DEFAULT now()
);
`)
	previous := ""
	for _, entry := range entries {
		if !strings.HasSuffix(entry.Name(), ".sql") {
			continue
		}
		match := migrationName.FindStringSubmatch(entry.Name())
		if !entry.Type().IsRegular() || match == nil {
			return "", fmt.Errorf("invalid migration file %q", entry.Name())
		}
		version := match[1]
		if version == previous {
			return "", fmt.Errorf("duplicate migration version %s", version)
		}
		previous = version
		body, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			return "", fmt.Errorf("read migration: %w", err)
		}
		checksum := fmt.Sprintf("%x", sha256.Sum256(body))
		fmt.Fprintf(&script, `SELECT
    EXISTS (SELECT FROM agentdock.schema_migrations WHERE version = '%s') AS already_applied,
    EXISTS (SELECT FROM agentdock.schema_migrations WHERE version = '%s' AND checksum <> '%s') AS checksum_mismatch
\gset
\if :checksum_mismatch
DO $$ BEGIN RAISE EXCEPTION 'checksum mismatch for migration %s'; END $$;
\endif
\if :already_applied
\else
%s
INSERT INTO agentdock.schema_migrations (version, checksum) VALUES ('%s', '%s');
\endif
`, version, version, checksum, version, body, version, checksum)
	}
	if previous == "" {
		return "", errors.New("no SQL migrations found")
	}
	script.WriteString("COMMIT;\n")
	return script.String(), nil
}

func (db database) command(ctx context.Context, options ...string) *exec.Cmd {
	args := []string{"-X", "-w", "-q", "-v", "ON_ERROR_STOP=1"}
	args = append(args, options...)
	args = append(args, "-f", "-")
	cmd := exec.CommandContext(ctx, "psql", args...)
	for _, entry := range os.Environ() {
		if !strings.HasPrefix(entry, "PG") {
			cmd.Env = append(cmd.Env, entry)
		}
	}
	cmd.Env = append(cmd.Env, db.env...)
	return cmd
}

func (db database) query(ctx context.Context, sql string) ([]byte, error) {
	cmd := db.command(ctx, "-A", "-t")
	cmd.Stdin = strings.NewReader(sql)
	out, err := cmd.Output()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		return nil, fmt.Errorf("execution storage query failed: %w", err)
	}
	return bytes.TrimSpace(out), nil
}
