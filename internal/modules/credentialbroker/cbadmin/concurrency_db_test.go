package cbadmin_test

import (
	"fmt"
	"sync"
	"testing"
)

// T-1681: writes of the credential race changes of the base address. The audit log gives the order in which the
// transactions happened: a change of the address that finds a stored credential discards it, so that what is stored
// at the end was written after the last change; two concurrent writes leave one row.
func TestWritesAgainstChangesOfAddress(t *testing.T) {
	t.Parallel()
	w := newWorld(t)
	w.create(t, body("crm"))
	addresses := []string{"https://one.example.test", "https://two.example.test"}
	const rounds, writers, updaters = 50, 4, 2
	var mu sync.Mutex
	addressOf := map[string]string{} // fingerprint -> the address in the answer of its write
	var wg sync.WaitGroup
	for n := range writers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range rounds {
				r := w.do(t, "PUT", w.path("crm", "credential"), obj{"secret": fmt.Sprintf("value-of-writer-%d-round-%d", n, i)})
				var c connectionJSON
				if r.Status != 200 {
					t.Errorf("a write: %d %s", r.Status, r.Body)
					return
				}
				r.JSON(t, &c)
				if c.Credential == nil {
					t.Error("a write answered no credential")
					return
				}
				mu.Lock()
				addressOf[c.Credential.Fingerprint] = c.BaseURL
				mu.Unlock()
			}
		}()
	}
	for n := range updaters {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range rounds {
				if r := w.do(t, "PATCH", w.path("crm"), obj{"base_url": addresses[(n+i)%2]}); r.Status != 200 {
					t.Errorf("a change: %d %s", r.Status, r.Body)
					return
				}
			}
		}()
	}
	wg.Wait()
	if t.Failed() {
		return
	}

	stored := false
	for _, a := range w.audit(t) {
		switch a.Action {
		case "connection_credential.write":
			if a.Detail["replaced"] != stored {
				t.Fatalf("a write says replaced=%v and a credential stored is %v", a.Detail["replaced"], stored)
			}
			stored = true
		case "connection.update":
			if _, moved := a.Detail["base_url"]; moved {
				if (a.Detail["credential_discarded"] == true) != stored {
					t.Fatalf("a change of address says discarded=%v and a credential stored is %v", a.Detail["credential_discarded"], stored)
				}
				stored = false
			}
		}
	}
	final := w.get(t, "crm")
	_, rows := w.rows(t)
	if rows > 1 || (rows == 1) != stored || (final.Credential != nil) != stored {
		t.Fatalf("%d rows, the log says stored=%v, the connection shows %v", rows, stored, final.Credential)
	}
	if stored && addressOf[final.Credential.Fingerprint] != final.BaseURL {
		t.Errorf("the stored credential was written for %s and the connection points to %s", addressOf[final.Credential.Fingerprint], final.BaseURL)
	}
	// Two concurrent writes leave one row.
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			w.write(t, "crm", "value-of-the-last-writes-0001")
		}()
	}
	wg.Wait()
	if _, rows := w.rows(t); rows != 1 {
		t.Errorf("%d rows after two concurrent writes", rows)
	}
}
