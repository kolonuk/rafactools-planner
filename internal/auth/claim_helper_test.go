package auth

import (
	"regexp"
	"strings"
)

var testNumberRe = regexp.MustCompile(`^(?:snco|oc)\.(\d+)@`)

// ClaimSquadron makes a squadron and its owner for tests that need several
// squadrons side by side. The squadron number is taken from an
// oc.<number>@ or snco.<number>@ address, and an address of any other shape is
// refused, so the existing fixtures read as they always did.
func (s *Service) ClaimSquadron(email, password, name string) (int64, string, error) {
	m := testNumberRe.FindStringSubmatch(strings.ToLower(strings.TrimSpace(email)))
	if m == nil {
		return 0, "", ErrEmailDomainNotAllowed
	}
	return s.createOwner(email, password, m[1], name, false)
}
