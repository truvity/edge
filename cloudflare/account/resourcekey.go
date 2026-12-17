package account

import (
	"fmt"

	"github.com/pulumi/pulumi/sdk/v3/go/pulumi"
)

// ResourceKey returns Cloudflare's resource key for a scope of one resource
// in accountID: the name a token policy's Resources map grants against, the
// same key NewChildToken writes. It is for callers that build a policy outside Pulumi
// (a disabled prototype token, or a token minted through the API) and must
// spell exactly the key a child token would carry, instead of keeping a copy
// of the key templates.
//
// accountID is required for WholeAccountScope and R2BucketScope; a zone's key
// does not use it. A nil scope, or one this package does not define, is an
// error, and so is a scope naming more than one resource (a ZonesScope of
// several zones): use ResourceKeys or Resources, which take every scope.
func ResourceKey(scope ChildTokenScope, accountID string) (string, error) {
	keys, err := ResourceKeys(scope, accountID)
	if err != nil {
		return "", err
	}

	if len(keys) != 1 {
		return "", fmt.Errorf("account: resource key: the scope names %d resources, not one — use account.ResourceKeys or account.Resources", len(keys))
	}

	return keys[0], nil
}

// ResourceKeys returns every resource key scope names in accountID, in
// order: one for WholeAccountScope, ZoneScope and R2BucketScope (the key
// ResourceKey returns), one per zone for ZonesScope. It refuses what
// ResourceKey refuses, but takes a scope of several resources.
func ResourceKeys(scope ChildTokenScope, accountID string) ([]string, error) {
	if scope == nil {
		return nil, fmt.Errorf("account: resource key: scope is unset")
	}

	if err := scope.validate(); err != nil {
		return nil, fmt.Errorf("account: resource key: %w", err)
	}

	if _, whole := scope.(WholeAccountScope); whole || isR2Bucket(scope) {
		if accountID == "" {
			return nil, fmt.Errorf("account: resource key: accountID is required for this scope")
		}
	}

	return scope.resourceKeys(accountID)
}

// Resources returns a token policy's Resources map for scope in accountID:
// every key of ResourceKeys mapped to "*", the map NewChildToken writes (as
// JSON) and the map a caller that builds a policy outside Pulumi sends. For
// every scope but ZonesScope it holds one key, so it is the same
// {key: "*"} map such a caller wrote from ResourceKey before.
func Resources(scope ChildTokenScope, accountID string) (map[string]string, error) {
	keys, err := ResourceKeys(scope, accountID)
	if err != nil {
		return nil, err
	}

	out := make(map[string]string, len(keys))
	for _, k := range keys {
		out[k] = "*"
	}

	return out, nil
}

func isR2Bucket(scope ChildTokenScope) bool {
	_, ok := scope.(R2BucketScope)

	return ok
}

// LookupPermissionGroupID resolves a permission group of accountID by its
// exact display name ("DNS Write") to the id a policy needs, through the
// provider's account-scoped list. Zero or several exact matches are errors:
// it knows no policy scope, so it cannot tell apart two groups Cloudflare
// gives the same name (see PermissionGroupScope) — use
// LookupPermissionGroupIDForScope when the policy's scope is known. Pass the
// explicit provider of the account as an invoke option, if there is one.
func LookupPermissionGroupID(ctx *pulumi.Context, accountID, name string, opts ...pulumi.InvokeOption) (string, error) {
	return lookupPermissionGroupID(ctx, accountID, name, "", opts...)
}

// LookupPermissionGroupIDForScope is LookupPermissionGroupID for a policy
// over scope: the lookup NewChildToken uses, for callers that declare a
// token resource of their own (see cloudflare/prototypes). A name with one
// exact match resolves as LookupPermissionGroupID does; a name Cloudflare
// defines more than once (an account-scoped and a zone-scoped "Access: Apps
// and Policies Write") is narrowed to the group whose scopes hold
// PermissionGroupScope(scope), and refused unless exactly one does.
func LookupPermissionGroupIDForScope(ctx *pulumi.Context, accountID, name string, scope ChildTokenScope, opts ...pulumi.InvokeOption) (string, error) {
	return lookupPermissionGroupID(ctx, accountID, name, PermissionGroupScope(scope), opts...)
}
