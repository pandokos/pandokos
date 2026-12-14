package vault

import (
	"bytes"
	"testing"

	"github.com/pandokos/pandokos/internal/kernel/organization"
	"github.com/pandokos/pandokos/internal/kernel/tenant"
)

// The associated data of the organization key and of the organization form are stored forms (ADR 0090): a change
// of one byte makes every wrapped key already written unreadable, and no round trip notices it because the
// sealer and the opener share the function. The bytes are pinned here, built by hand.
func TestOrganizationAADLayout(t *testing.T) {
	var org organization.ID
	var tn tenant.ID
	for i := range org {
		org[i] = byte(0x10 + i)
		tn[i] = byte(0x20 + i)
	}
	hand := func(label string, ids ...[]byte) []byte {
		b := append([]byte(label), 0)
		for _, id := range ids {
			b = append(b, id...)
		}
		return append(b, 0, 0, 0, 7)
	}
	if got, want := OrganizationKeyAAD(org, 7), hand("pandokos/okek/v1", org[:]); !bytes.Equal(got, want) {
		t.Errorf("the associated data of an organization key is %x, want %x", got, want)
	}
	if got, want := OrganizationDataAAD(org, tn, 7), hand("pandokos/dek/v2", org[:], tn[:]); !bytes.Equal(got, want) {
		t.Errorf("the associated data of the organization form is %x, want %x", got, want)
	}
}
