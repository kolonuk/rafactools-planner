package auth

import (
	"regexp"
	"strings"
)

var testNumberRe = regexp.MustCompile(`^(?:snco|oc)\.(\d+)@`)

// ClaimSquadron makes a squadron and its owner for tests that need several
// squadrons side by side. The squadron number is taken from an
// oc.<number>@ or snco.<number>@ username; any other shape is refused.
func (s *Service) ClaimSquadron(username, password, name string) (int64, error) {
	m := testNumberRe.FindStringSubmatch(strings.ToLower(strings.TrimSpace(username)))
	if m == nil {
		return 0, ErrUsernameInvalid
	}
	return s.createOwner(username, password, m[1], name, false)
}

// addMember creates a member of the squadron with a known password, through the
// same join-link path real members use.
func (s *Service) addMember(squadronID, by int64, username, password string) (int64, error) {
	tok, err := s.CreateJoinLink(squadronID, by)
	if err != nil {
		return 0, err
	}
	id, _, err := s.JoinWithLink(tok, username, password)
	return id, err
}
