package detect

import (
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/jsontext"
	"github.com/pandokos/pandokos/internal/modules/pseudonymization/policy"
)

// Scanned is what Scan found in the views of a call, and the settings of the rules that Find needs. It holds no
// expression.
type Scanned struct{}

// Scan finds once what depends on the texts and the rules alone: the checked patterns, the custom patterns, the
// terms and the occurrences of the allow values. rules is the policy of the call, compiled; policy.Baseline() when
// no policy applies. It reads no scope and is called before one is read.
func (p *Pipeline) Scan(views []jsontext.View, rules *policy.Compiled) Scanned { return Scanned{} }
