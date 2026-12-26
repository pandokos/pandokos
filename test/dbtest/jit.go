package dbtest

import "testing"

// CompileEverything makes the sessions that begin from now on compile every statement just in time, whatever its
// cost, unless they turn that off.
func (d *Database) CompileEverything(tb testing.TB) {
	tb.Helper()
	ctx, cancel := ctx30()
	defer cancel()
	conn := d.Super(tb)
	// It answers false where the setting is off, as it is by default since PostgreSQL 19.
	if _, err := conn.Exec(ctx, "SET jit = on"); err != nil {
		tb.Fatalf("jit = on: %v", err)
	}
	var available bool
	if err := conn.QueryRow(ctx, "SELECT pg_jit_available()").Scan(&available); err != nil || !available {
		tb.Fatalf("the database cannot compile (%v): the test proves nothing", err)
	}
	for _, setting := range []string{"jit = on", "jit_above_cost = 0"} {
		if _, err := conn.Exec(ctx, "ALTER DATABASE "+ident(d.Name)+" SET "+setting); err != nil {
			tb.Fatalf("%s: %v", setting, err)
		}
	}
}

// RefuseJIT makes every read of a row of the ledger or of its rollup fail in a transaction that may compile just in
// time. A superuser is not concerned.
func (d *Database) RefuseJIT(tb testing.TB) {
	tb.Helper()
	ctx, cancel := ctx30()
	defer cancel()
	conn := d.Super(tb)
	for _, q := range []string{
		"GRANT USAGE ON SCHEMA public TO PUBLIC",
		`CREATE FUNCTION public.jit_is_off() RETURNS boolean LANGUAGE plpgsql VOLATILE AS $$
		BEGIN
			IF current_setting('jit') <> 'off' THEN
				RAISE EXCEPTION 'the usage is read with just-in-time compilation';
			END IF;
			RETURN true;
		END $$`,
		"CREATE POLICY jit_is_off ON pandokos.usage_record AS RESTRICTIVE FOR SELECT USING (public.jit_is_off())",
		"CREATE POLICY jit_is_off ON pandokos.usage_rollup AS RESTRICTIVE FOR SELECT USING (public.jit_is_off())",
	} {
		if _, err := conn.Exec(ctx, q); err != nil {
			tb.Fatalf("%s: %v", q, err)
		}
	}
}
