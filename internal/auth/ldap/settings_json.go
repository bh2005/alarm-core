package ldap

import "encoding/json"

func marshal(s Settings) (string, error) {
	b, err := json.Marshal(s)
	return string(b), err
}

// unmarshal reads stored settings on top of pre-filled defaults, so fields
// added in later versions keep their default when absent in old rows.
func unmarshal(raw string, s *Settings) error {
	if err := json.Unmarshal([]byte(raw), s); err != nil {
		return err
	}
	if s.GroupRoles == nil {
		s.GroupRoles = map[string]string{}
	}
	if s.DefaultRoles == nil {
		s.DefaultRoles = []string{}
	}
	return nil
}
