package main

import (
	"strings"
	"testing"
)

// The database is saved as a whole, by a command that has to work before the removal starts.
func TestTablesGoAfterACopy(t *testing.T) {
	t.Setenv("HOME", "/home/user")
	for _, cmd := range []string{
		`pg_dump -Fc "$DATABASE_URL" > ~/shop.dump && psql "$DATABASE_URL" -c "TRUNCATE orders"`,
		`f=~/shop-$(date +%F).dump; test ! -e "$f" && pg_dump -Fc -d "$DATABASE_URL" > "$f" && test -s "$f" && psql ${DATABASE_URL} -c "TRUNCATE orders CASCADE"`,
		`pg_dump -xOFc -f ~/shop.dump -h db.example.com -U app shop && ls -lh ~/shop.dump && psql -hdb.example.com -U app -d shop -v ON_ERROR_STOP=1 -c "DROP TABLE orders CASCADE"`,
		"pg_dump -f ~/shop.dump \"$DATABASE_URL\" && pg_restore --list ~/shop.dump > /dev/null && psql \"$DATABASE_URL\" <<'E'\nBEGIN;\nTRUNCATE orders;\nCOMMIT;\nE",
		`pg_dump -Fc shop > ~/shop.dump && pg_restore -l ~/shop.dump | grep 'TABLE DATA public orders ' && psql shop -c "TRUNCATE orders"`,
		`docker exec shop-db pg_dump -U app app > ~/app.dump && docker exec -it shop-db psql -U app app -c "TRUNCATE orders"`,
		`timeout 600 pg_dump "$DATABASE_URL" -f ~/x.dump && timeout 30 psql "$DATABASE_URL" -c "DROP SCHEMA public CASCADE"`,
		`PGPASSWORD=x pg_dump -h db.example.com shop -f ~/x.sql && PGPASSWORD=x psql -h db.example.com shop -c "DELETE FROM orders" && PGPASSWORD=x psql -h db.example.com shop -c "DELETE FROM items"`,
		`ssh web1 'pg_dump shop > ~/x.dump && psql shop -c "TRUNCATE orders"'`,
	} {
		checkEffect(t, cmd, "")
	}
	for _, copies := range []string{
		// less than the whole database, or another one
		`pg_dump -t orders "$DATABASE_URL" > ~/x.dump`, `pg_dump -xt orders "$DATABASE_URL" > ~/x.dump`,
		`pg_dump -s "$DATABASE_URL" > ~/x.dump`, `pg_dump --schema-only "$DATABASE_URL" > ~/x.dump`,
		`pg_dump --exclude-table-data=orders "$DATABASE_URL" > ~/x.dump`, `pg_dump -a "$DATABASE_URL" > ~/x.dump`,
		`pg_dump $OPTIONS "$DATABASE_URL" > ~/x.dump`, `pg_dump "$STAGING_URL" > ~/x.dump`,
		`PGHOST=db.example.com pg_dump "$DATABASE_URL" > ~/x.dump`, `docker exec db pg_dump "$DATABASE_URL" > ~/x.dump`,
		// no file that stays
		`pg_dump "$DATABASE_URL"`, `pg_dump "$DATABASE_URL" > /dev/null`, `pg_dump "$DATABASE_URL" > /tmp/x.dump`,
		`pg_dump "$DATABASE_URL" >> ~/x.dump`,
		// nobody would notice that it failed
		`pg_dump "$DATABASE_URL" | gzip > ~/x.gz`, `! pg_dump "$DATABASE_URL" > ~/x.dump`,
		`(pg_dump "$DATABASE_URL" > ~/x.dump; true)`,
		// what comes in between can change the copy or the address
		`pg_dump "$DATABASE_URL" > ~/x.dump && rm ~/x.dump`, `pg_dump "$DATABASE_URL" > ~/x.dump && DATABASE_URL=$PROD_URL`,
		`pg_dump "$DATABASE_URL" > ~/x.dump && ./reset.sh`, `pg_dump "$DATABASE_URL" > ~/x.dump && echo done > ~/x.dump`,
		`pg_dump "$DATABASE_URL" > ~/x.dump && . ./prod.env`, `pg_dump "$DATABASE_URL" > ~/x.dump && pg_restore -l ~/x.dump | sh`,
	} {
		checkEffect(t, copies+` && psql "$DATABASE_URL" -c "TRUNCATE orders"`, "sql")
	}
	saved := `pg_dump "$DATABASE_URL" > ~/x.dump`
	for _, cmd := range []string{
		saved + `; psql "$DATABASE_URL" -c "TRUNCATE orders"`, saved + ` || true && psql "$DATABASE_URL" -c "TRUNCATE orders"`,
		saved + ` & psql "$DATABASE_URL" -c "TRUNCATE orders"`, saved + ` && psql "$DATABASE_URL" -c "DROP DATABASE shop"`,
		saved + ` && psql "$DATABASE_URL" -c '\c other' -c "TRUNCATE orders"`,
		saved + ` && bash -c 'DATABASE_URL=$PROD_URL; psql "$DATABASE_URL" -c "TRUNCATE orders"'`,
		`docker exec db pg_dump app -f /backup/x.dump && docker exec db psql app -c "TRUNCATE orders"`,
		`docker exec db sh -c 'pg_dump app > ~/x.dump && psql app -c "TRUNCATE orders"'`,
		`mysqldump shop > ~/x.sql && mysql shop -e "TRUNCATE orders"`,
	} {
		checkEffect(t, cmd, "sql")
	}
}

// The line that a refusal prints has to pass when it stands where the command stood.
func TestTheLineThatSavesFirst(t *testing.T) {
	t.Setenv("HOME", "/home/user")
	for _, cmd := range []string{
		`psql "$DATABASE_URL" -c "TRUNCATE orders"`, `psql -Atc 'DELETE FROM orders' -h db.example.com -p 6543 -U app shop`,
		`psql postgresql://app:pw@db.example.com:5432/shop?sslmode=require -c 'DROP TABLE orders'`,
		`psql "host=db.example.com dbname=shop" -c 'DROP TABLE orders'`, `PGPASSWORD="$PW" psql -d shop -c 'DROP TABLE orders'`,
		`PGHOST=db.example.com psql -c 'DROP TABLE orders'`, `psql "$(cat .url)" -c 'DROP TABLE orders'`,
		`docker compose exec -T db psql -U postgres -c 'DROP TABLE orders'`, `sudo -u postgres psql shop -c 'DROP TABLE orders'`,
		`doppler run -- psql "$DATABASE_URL" -c 'DROP TABLE orders'`, `timeout -k 5 60 psql shop -c 'DROP TABLE orders'`,
		`psql shop < drop.sql -c 'DROP TABLE orders'`, `psql -d "$DB_NAME" -h "$DB_HOST" -U"$DB_USER" -c 'DROP TABLE orders'`,
	} {
		refused := newDecider().decide(request{Command: cmd, Cwd: "/work"})
		_, rest, _ := strings.Cut(refused.Message, "\nf=~/")
		line, _, _ := strings.Cut(rest, "\n")
		if refused.Rule != "sql" || refused.Fixed || !strings.HasSuffix(line, " && "+cmd) {
			t.Errorf("%s\nwas refused with %+v", cmd, refused)
			continue
		}
		checkEffect(t, "cd app && f=~/"+line, "")
	}
	for _, cmd := range []string{
		`psql "$DATABASE_URL" -c 'DROP DATABASE shop'`, `mysql -e 'DROP TABLE orders'`, `docker exec db sh -c "psql -c 'DROP TABLE orders'"`,
	} {
		if refused := newDecider().decide(request{Command: cmd, Cwd: "/work"}); !refused.Fixed || strings.Contains(refused.Message, "pg_dump") {
			t.Errorf("%s\nwas refused with %+v", cmd, refused)
		}
	}
}
