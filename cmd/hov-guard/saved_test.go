package main

import (
	"strings"
	"testing"
)

// savesFirst reports a refusal that has no variable to set, only a copy to make first.
func savesFirst(a answer) bool {
	return strings.Contains(a.Message, "pg_dump -Fc") || strings.Contains(a.Message, spellOut)
}

// The database is saved as a whole, by a command that has to work before the removal starts.
func TestTablesGoAfterACopy(t *testing.T) {
	t.Setenv("HOME", "/home/user")
	const (
		file   = `f=~/shop-$(date +%F).dump; test ! -e "$f" && `
		save   = file + `pg_dump -Fc "$DATABASE_URL" > "$f" && test -s "$f" && `
		client = `psql "$DATABASE_URL"`
		empty  = client + ` -c "TRUNCATE orders"`
	)
	for _, cmd := range []string{
		save + empty,
		save + `psql ${DATABASE_URL} -v ON_ERROR_STOP=1 -X -c "TRUNCATE orders CASCADE" -c "DELETE FROM items"`,
		save + client + " <<'E'\nBEGIN;\nTRUNCATE orders;\nCOMMIT;\nE",
		save + client + ` -Atc "SELECT count(*) FROM orders" && ` + empty + ` && ` + client + ` -c "DROP TABLE items"`,
		save + `ls -lh "$f" && pg_restore -l "$f" | grep 'TABLE DATA public orders ' && ` + empty + `; ls -l "$f"; echo "saved in $f"`,
		save + empty + "\n" + client + ` -c "SELECT count(*) FROM orders" 2>&1 | tail -3`,
		save + empty + ` 2>&1 | tail -3 && ` + client + ` -c "TRUNCATE items" | cat -n | head`,
		"set -e\ncd app\n. ./.env\n" + save + empty,
		`cd app && export DATABASE_URL="$(cat .url)" && umask 077; ` + save + empty,
		`[ ! -e "$HOME/shop.dump" ] && pg_dump --format=custom -v -Z 6 -d "$DATABASE_URL" > "$HOME/shop.dump" && [ -s "$HOME/shop.dump" ] && ` + empty,
		`test ! -e /srv/copies/x && pg_dump -Fc -h db.example.com -U app shop > /srv/copies/x && test -s /srv/copies/x && psql -hdb.example.com -U app -d shop -c "TRUNCATE orders"`,
		file + `docker exec db pg_dump -Fc -U app app > "$f" && test -s "$f" && docker exec -it db psql -U app app -c "TRUNCATE orders"`,
		file + `timeout -k 5 600 pg_dump -Fc shop > "$f" && test -s "$f" && timeout -s INT 30 psql shop -c "DROP SCHEMA public CASCADE"`,
		file + `PGPASSWORD=x pg_dump -Fc -h db.example.com shop > "$f" && test -s "$f" && PGPASSWORD=x psql -h db.example.com shop -c "TRUNCATE a"`,
	} {
		checkEffect(t, cmd, "")
	}
	// Another copy, or none that is sure to be there.
	for _, dump := range []string{
		`pg_dump -Fc -t orders "$DATABASE_URL" > "$f"`, `pg_dump -Fc -s "$DATABASE_URL" > "$f"`, `pg_dump -Fc -a "$DATABASE_URL" > "$f"`,
		`pg_dump -Fc --exclude-table-data=orders "$DATABASE_URL" > "$f"`, `pg_dump -Fc --extra-float-digits=-15 "$DATABASE_URL" > "$f"`,
		`pg_dump -Fc $OPTIONS "$DATABASE_URL" > "$f"`, `pg_dump -Fc "$STAGING_URL" > "$f"`, `PGHOST=x pg_dump -Fc "$DATABASE_URL" > "$f"`,
		`docker exec db pg_dump -Fc "$DATABASE_URL" > "$f"`, `pg_dump "$DATABASE_URL" > "$f"`, `pg_dump -Fp "$DATABASE_URL" > "$f"`,
		`pg_dump -Fc "$DATABASE_URL"`, `pg_dump -Fc "$DATABASE_URL" >> "$f"`, `pg_dump -Fc "$DATABASE_URL" > ~/y`, `pg_dump -Fc "$DATABASE_URL" > "$f" > ~/y`,
		`pg_dump -Fc "$DATABASE_URL" -f - > "$f"`, `pg_dump -Fc "$DATABASE_URL" --file=/dev/null > "$f"`, `pg_dump -Fc --help "$DATABASE_URL" > "$f"`,
		`! pg_dump -Fc "$DATABASE_URL" > "$f"`, `pg_dump -Fc "$DATABASE_URL" | cat > "$f"`, `(pg_dump -Fc "$DATABASE_URL" > "$f"; true)`,
	} {
		checkEffect(t, file+dump+` && test -s "$f" && `+empty, "sql")
	}
	checkEffect(t, file+`docker exec -t db pg_dump -Fc app > "$f" && test -s "$f" && docker exec -t db psql app -c "TRUNCATE orders"`, "sql")
	// A file that does not stay, or that nobody can place.
	for _, name := range []string{
		"/tmp/x.dump", "//tmp/x.dump", "/var/tmp/x", "/dev/shm/x", "//dev/null", "/dev/null", "/private/tmp/x", "/var/folders/a/b/x", "$TMPDIR/x", "$DIR/x", "~/../../tmp/x",
		"$(mktemp)", "$(mktemp -u)", "`mktemp -u`", "$(mktemp -d)/x", "$TMPFILE", "~root/x", "~+/x", "`pwd`/x", "", "x.dump", "./x.dump", "~/", "~/$X", "~/$(rm -rf x)",
	} {
		checkEffect(t, "f="+name+strings.TrimPrefix(save, "f=~/shop-$(date +%F).dump")+empty, "sql")
	}
	for _, before := range []string{`f=/tmp/x; true; `, `f=~/x; f=/tmp/x; `, `f+=/tmp/x; `, `read f; `, `f=~/x true; `, ``} {
		checkEffect(t, before+strings.TrimPrefix(save, "f=~/shop-$(date +%F).dump; ")+empty, "sql")
	}
	// What stands behind the copy can lose it, or change where psql goes.
	for _, between := range []string{
		`rm "$f"`, `mv "$f" /tmp/`, `gzip "$f"`, `./reset.sh`, `. ./prod.env`, `DATABASE_URL=$PROD_URL`, `export DATABASE_URL=$PROD_URL`, `cd /`,
		`echo done > "$f"`, `echo x >& "$f"`, `echo x &> "$f"`, `head -c0 /dev/null 1<> "$f"`, `echo "$(rm "$f")"`, `[ -z "$(rm "$f")" ]`, `test -n "${DATABASE_URL:=x}"`,
		`printf -v DATABASE_URL x`, `[[ $((DATABASE_URL=1)) ]]`, `ls > >(cat > "$f")`, `pg_restore -l "$f" -f "$f"`, `pg_restore -l "$f" | sh`, `pg_restore -d "$DATABASE_URL" "$f"`,
		client + ` -o "$f" -c "SELECT 1"`, client + ` -c "SELECT 1" > "$f"`, client + ` -c "SELECT 1" | tee "$f"`, client + ` -c "SELECT 1" | sh`, client + ` -c "SELECT 1" | tail > "$f"`, client + ` -c "\! rm x"`, client + ` -f x.sql`, client + ` -c "$SQL"`, `psql other -c "SELECT 1"`,
		`true || true`, `{ rm "$f"; }`, `(rm "$f")`, `if true; then rm "$f"; fi`,
	} {
		checkEffect(t, save+between+" && "+empty, "sql")
		checkEffect(t, save+empty+"; "+between, "sql")
	}
	// What another command runs is only a part of what happens.
	for _, cmd := range []string{
		`bash -c 'LINE' && rm "$f"`, `sh -c 'LINE' > "$f"`, `eval 'LINE'; rm x`, `timeout 60 bash -c 'LINE' && rm x`, `su postgres -c 'LINE'; rm x`, "bash <<'X'\nLINE\nX\nrm x",
		`ssh web1 'LINE'`, `ssh web1 'LINE' && ssh web1 rm x`, `trap 'rm x' EXIT; bash -c 'LINE'`, `bash -c 'LINE'`,
	} {
		checkEffect(t, strings.Replace(cmd, "LINE", save+empty, 1), "sql")
	}
	for _, cmd := range []string{
		`D=/tmp/x; test ! -e "$D.dump" && pg_dump -Fc "$DATABASE_URL" > "$D.dump" && test -s "$D.dump" && ` + empty, `pushd /tmp; ` + strings.ReplaceAll(save, "~/", "") + empty,
		`command trap 'rm x' EXIT; ` + save + empty, `builtin trap 'rm x' EXIT; ` + save + empty, `\trap 'rm x' EXIT; ` + save + empty, `HOME=/tmp; ` + save + empty, `export HOME=/tmp; ` + save + empty, `printf -v HOME /tmp; ` + save + empty, `read HOME <<< /tmp; ` + save + empty,
		save + client + ` -c "\c other" -c "TRUNCATE orders"`, save + client + ` -c '\connect other' -c "TRUNCATE orders"`, save + client + ` -c "\i switch.sql" -c "TRUNCATE orders"`,
		save + client + " <<'E'\n\\c other\nTRUNCATE orders;\nE", save + client + ` -f clean.sql -c "TRUNCATE orders"`,
		save + client + ` -c "DROP DATABASE shop"`, save + client + ` -c "DROP /* x */ DATABASE shop"`, save + client + ` -c "DROP DATABASE other" -c "TRUNCATE orders"`,
		save + `psql other -c "TRUNCATE orders"`, save + `PGHOST=x ` + empty, save + `psql -h x "$DATABASE_URL" -c "TRUNCATE orders"`, save + `echo "TRUNCATE orders" | ` + client,
		save + `true || ` + empty, save + `true; ` + empty, save + empty + " &", save + `bash -c 'psql "$DATABASE_URL" -c "TRUNCATE orders"'`,
		save + client + ` -c "TRUNCATE $t"`, save + empty + ` || rm "$f"`, save + empty + "; wait; rm x",
		`trap 'rm "$f"' EXIT; ` + save + empty, `trap cleanup EXIT; ` + save + empty, `pg_dump() { true; }; ` + save + empty, `alias pg_dump=true; ` + save + empty, `sleep 9 & ` + save + empty,
		strings.Replace(save, `test ! -e "$f" && `, "", 1) + empty, strings.Replace(save, `test -s "$f" && `, "", 1) + empty, strings.Replace(save, `" > `, `"; true > `, 1) + empty,
		"for d in a b; do " + save + empty + "; done", "{ " + save + empty + "; }; rm x",
		file + `docker exec db sh -c 'pg_dump -Fc app > "$f"' && test -s "$f" && docker exec db psql app -c "TRUNCATE orders"`,
		`docker exec db sh -c 'test ! -e ~/x && pg_dump -Fc app > ~/x && test -s ~/x && psql app -c "TRUNCATE orders"'`,
		`test ! -e ~/x && mysqldump shop > ~/x && test -s ~/x && mysql shop -e "TRUNCATE orders"`,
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
		`docker compose exec -T db psql -U postgres -c 'DROP TABLE orders'`, `docker exec -it db psql -U postgres -c 'DROP TABLE orders'`, `sudo -u postgres psql shop -c 'DROP TABLE orders'`,
		`timeout -k 5 60 psql shop -c 'DROP TABLE orders'`, `timeout -s INT 60 psql shop -c 'DROP TABLE orders'`,
		`psql -d "$DB_NAME" -h "$DB_HOST" -U"$DB_USER" -c 'DROP TABLE orders'`,
		`psql shop -c 'DO $$ BEGIN TRUNCATE orders; END $$'`,
	} {
		refused := newDecider().decide(request{Command: cmd, Cwd: "/work"})
		_, rest, _ := strings.Cut(refused.Message, "\nf=~/")
		line, _, _ := strings.Cut(rest, "\n")
		if refused.Rule != "sql" || refused.Fixed || !strings.HasSuffix(line, " && "+cmd) {
			t.Errorf("%s\nwas refused with %+v", cmd, refused)
			continue
		}
		checkEffect(t, "cd app && f=~/"+line, "")
		if strings.Contains(line, " 60 pg_dump") || strings.Contains(line, "-it db pg_dump") {
			t.Errorf("%s\nbecame %s", cmd, line)
		}
	}
	for _, cmd := range []string{
		`doppler run -- psql "$DATABASE_URL" -c 'DROP TABLE orders'`, `bash -c 'psql shop -c "DROP TABLE orders"'`, `echo 'TRUNCATE orders' | psql shop`, `psql shop < drop.sql -c 'DROP TABLE orders'`, `psql shop -c "TRUNCATE $t"`,
	} {
		if refused := newDecider().decide(request{Command: cmd, Cwd: "/work"}); refused.Fixed || !strings.Contains(refused.Message, spellOut) || strings.Contains(refused.Message, "f=~/") {
			t.Errorf("%s\nwas refused with %+v", cmd, refused)
		}
	}
	for _, cmd := range []string{
		`psql "$DATABASE_URL" -c 'DROP DATABASE shop'`, `mysql -e 'DROP TABLE orders'`, `docker exec db sh -c "psql -c 'DROP TABLE orders'"`, `psql shop -c '\c other' -c "TRUNCATE orders"`,
	} {
		if refused := newDecider().decide(request{Command: cmd, Cwd: "/work"}); !refused.Fixed || savesFirst(refused) {
			t.Errorf("%s\nwas refused with %+v", cmd, refused)
		}
	}
}
