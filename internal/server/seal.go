package server

import (
	"encoding/json"
	"errors"

	"gatekeep/internal/db"
	"gatekeep/internal/vault"
)

// sealState says whether a resource's settings are the ones its secrets were saved with.
type sealState string

const (
	// resourceSealed settings match the secrets.
	resourceSealed sealState = "sealed"
	// resourceUnreviewed secrets were saved before settings were sealed, so
	// nothing proves the settings are still the ones the user entered.
	resourceUnreviewed sealState = "review"
	// resourceChanged settings or secrets were edited outside GateKeep.
	resourceChanged sealState = "changed"
)

var (
	errResourceUnreviewed = errors.New("This resource's settings must be reviewed in GateKeep before commands can run on it.")
	errResourceChanged    = errors.New("This resource was changed outside GateKeep, so commands cannot run on it.")
	errResourceReplaced   = errors.New("The resource was renamed or replaced after this request was sent.")
)

func (s *Server) openResource(resource db.Resource) (map[string]string, sealState, error) {
	if len(resource.SecretsCiphertext) == 0 {
		// GateKeep seals every resource, even one without secrets.
		return nil, resourceChanged, nil
	}
	state := resourceSealed
	plain, err := s.vault.Open(resource.SecretsCiphertext, resource.SealLabel())
	if errors.Is(err, vault.ErrWrongPassword) {
		state = resourceUnreviewed
		plain, err = s.vault.Open(resource.SecretsCiphertext, nil)
	}
	if errors.Is(err, vault.ErrWrongPassword) {
		return nil, resourceChanged, nil
	}
	if err != nil {
		return nil, "", err
	}
	secrets := map[string]string{}
	if err := json.Unmarshal(plain, &secrets); err != nil {
		return nil, resourceChanged, nil
	}
	return secrets, state, nil
}

// openForCall returns the secrets for a request the user approved.
func (s *Server) openForCall(resource db.Resource, call db.ToolCall) (map[string]string, error) {
	secrets, state, err := s.openResource(resource)
	switch {
	case err != nil:
		return nil, err
	case state == resourceUnreviewed:
		return nil, errResourceUnreviewed
	case state != resourceSealed:
		return nil, errResourceChanged
	case resource.Name != call.ResourceName || resource.Type != call.ResourceType:
		// The names of two resources could be swapped while a request is queued
		// and then put back. The user approved the name on the request.
		return nil, errResourceReplaced
	}
	return secrets, nil
}

func (s *Server) sealSecrets(secrets map[string]string) func(db.Resource) ([]byte, error) {
	return func(resource db.Resource) ([]byte, error) {
		plain, err := json.Marshal(secrets)
		if err != nil {
			return nil, err
		}
		return s.vault.Seal(plain, resource.SealLabel())
	}
}
