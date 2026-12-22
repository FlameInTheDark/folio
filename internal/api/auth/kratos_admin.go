package auth

import (
	"context"
	"fmt"
	"strings"

	ory "github.com/ory/client-go"
)

// KratosAdmin wraps the Ory Kratos Admin API used by the backend for session
// revocation, account state changes, cleanup of rejected identities, and
// removing transient registration traits.
type KratosAdmin struct {
	client *ory.APIClient
}

func NewKratosAdminClient(adminURL string) *KratosAdmin {
	cfg := ory.NewConfiguration()
	if strings.TrimSpace(adminURL) != "" {
		cfg.Servers = ory.ServerConfigurations{{URL: strings.TrimRight(adminURL, "/")}}
	}
	return &KratosAdmin{client: ory.NewAPIClient(cfg)}
}

func (k *KratosAdmin) SetIdentityState(ctx context.Context, identityID string, active bool) error {
	if k == nil || k.client == nil || strings.TrimSpace(identityID) == "" {
		return fmt.Errorf("kratos admin client is unavailable")
	}
	identity, _, err := k.client.IdentityAPI.GetIdentity(ctx, identityID).Execute()
	if err != nil {
		return fmt.Errorf("unable to load identity: %w", err)
	}
	state := "inactive"
	if active {
		state = "active"
	}
	body := ory.UpdateIdentityBody{
		SchemaId: identity.GetSchemaId(),
		State:    state,
		Traits:   traitsMap(identity.GetTraits()),
	}
	if _, _, err := k.client.IdentityAPI.UpdateIdentity(ctx, identityID).UpdateIdentityBody(body).Execute(); err != nil {
		return fmt.Errorf("unable to update identity state: %w", err)
	}
	return nil
}

func (k *KratosAdmin) RevokeSessions(ctx context.Context, identityID string) error {
	if k == nil || k.client == nil || strings.TrimSpace(identityID) == "" {
		return fmt.Errorf("kratos admin client is unavailable")
	}
	if _, err := k.client.IdentityAPI.DeleteIdentitySessions(ctx, identityID).Execute(); err != nil {
		return fmt.Errorf("unable to revoke sessions: %w", err)
	}
	return nil
}

func (k *KratosAdmin) DisableSession(ctx context.Context, sessionID string) error {
	if k == nil || k.client == nil || strings.TrimSpace(sessionID) == "" {
		return fmt.Errorf("kratos admin client is unavailable")
	}
	if _, err := k.client.IdentityAPI.DisableSession(ctx, sessionID).Execute(); err != nil {
		return fmt.Errorf("unable to disable session: %w", err)
	}
	return nil
}

func (k *KratosAdmin) DeleteIdentity(ctx context.Context, identityID string) error {
	if k == nil || k.client == nil || strings.TrimSpace(identityID) == "" {
		return fmt.Errorf("kratos admin client is unavailable")
	}
	if _, err := k.client.IdentityAPI.DeleteIdentity(ctx, identityID).Execute(); err != nil {
		return fmt.Errorf("unable to delete identity: %w", err)
	}
	return nil
}

// RemoveTrait removes a transient trait (such as invite_code) from an identity
// after registration succeeded so invite codes are not retained in Kratos.
func (k *KratosAdmin) RemoveTrait(ctx context.Context, identityID, key string) error {
	if k == nil || k.client == nil || strings.TrimSpace(identityID) == "" {
		return fmt.Errorf("kratos admin client is unavailable")
	}
	identity, _, err := k.client.IdentityAPI.GetIdentity(ctx, identityID).Execute()
	if err != nil {
		return fmt.Errorf("unable to load identity: %w", err)
	}
	traits := traitsMap(identity.GetTraits())
	if _, ok := traits[key]; !ok {
		return nil
	}
	delete(traits, key)
	state := identity.GetState()
	if state == "" {
		state = "active"
	}
	body := ory.UpdateIdentityBody{
		SchemaId: identity.GetSchemaId(),
		State:    state,
		Traits:   traits,
	}
	if _, _, err := k.client.IdentityAPI.UpdateIdentity(ctx, identityID).UpdateIdentityBody(body).Execute(); err != nil {
		return fmt.Errorf("unable to remove identity trait: %w", err)
	}
	return nil
}

func traitsMap(value interface{}) map[string]interface{} {
	if existing, ok := value.(map[string]interface{}); ok && existing != nil {
		return existing
	}
	return map[string]interface{}{}
}
