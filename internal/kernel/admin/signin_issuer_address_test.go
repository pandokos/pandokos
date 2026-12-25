package admin

import "testing"

// An issuer at an address that no connection may reach is refused when it is saved, whether or not the
// installation lists its host; a private address stays accepted when listed.
func TestCheckSigninIssuerRefusesForbiddenAddresses(t *testing.T) {
	forbidden := []string{"169.254.1.1", "[fe80::1]", "[::ffff:169.254.1.1]", "[64:ff9b:1::a9fe:101]", "168.63.129.16", "169.254.169.254"}
	listed := []string{"10.1.2.3", "fe80::1", "::ffff:169.254.1.1", "64:ff9b:1::a9fe:101"}
	listed = append(listed, "169.254.1.1", "168.63.129.16", "169.254.169.254")
	for _, hosts := range [][]string{nil, listed} {
		s := &server{orgOIDC: OrganizationOIDCOptions{PrivateHosts: hosts}}
		for _, host := range forbidden {
			err := s.checkSigninIssuer("https://" + host + "/")
			if err == nil {
				t.Errorf("%s with %v listed: accepted", host, hosts)
			}
		}
	}
	s := &server{orgOIDC: OrganizationOIDCOptions{PrivateHosts: listed}}
	if err := s.checkSigninIssuer("https://10.1.2.3/"); err != nil {
		t.Errorf("a listed private address: %v", err)
	}
}
