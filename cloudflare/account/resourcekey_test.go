package account

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Placeholder ids: 32 lowercase hex characters, the shape Cloudflare uses.
const (
	keyTestAcct  = "0123456789abcdef0123456789abcdef"
	keyTestZone  = "fedcba9876543210fedcba9876543210"
	keyTestZone2 = "00000000000000000000000000000002"
	keyTestZone3 = "00000000000000000000000000000003"
)

func TestResourceKey(t *testing.T) {
	const (
		acct = keyTestAcct
		zone = keyTestZone
	)

	for _, tc := range []struct {
		name  string
		scope ChildTokenScope
		acct  string
		want  string
		err   string
	}{
		{"account", WholeAccountScope{}, acct, "com.cloudflare.api.account." + acct, ""},
		{"zone ignores the account", ZoneScope{ZoneID: zone}, "", "com.cloudflare.api.account.zone." + zone, ""},
		{"bucket default jurisdiction", R2BucketScope{Bucket: "logs-bucket"}, acct, "com.cloudflare.edge.r2.bucket." + acct + "_default_logs-bucket", ""},
		{"bucket eu", R2BucketScope{Bucket: "logs-bucket", Jurisdiction: "eu"}, acct, "com.cloudflare.edge.r2.bucket." + acct + "_eu_logs-bucket", ""},
		{"account without id", WholeAccountScope{}, "", "", "accountID is required"},
		{"bucket without id", R2BucketScope{Bucket: "logs-bucket"}, "", "", "accountID is required"},
		{"bad zone", ZoneScope{ZoneID: "nope"}, acct, "", "zoneId"},
		{"bad bucket", R2BucketScope{Bucket: "A"}, acct, "", "bucket"},
		{"nil", nil, acct, "", "unset"},
		{"zones of one", ZonesScope{ZoneIDs: []string{zone}}, "", "com.cloudflare.api.account.zone." + zone, ""},
		{"zones of two is not one key", ZonesScope{ZoneIDs: []string{zone, keyTestZone2}}, acct, "", "names 2 resources"},
		{"empty zones", ZonesScope{}, acct, "", "at least one zone id"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ResourceKey(tc.scope, tc.acct)
			if tc.err != "" {
				if err == nil || !strings.Contains(err.Error(), tc.err) {
					t.Fatalf("got %v, want an error with %q", err, tc.err)
				}

				return
			}

			if err != nil || got != tc.want {
				t.Fatalf("got %q, %v; want %q", got, err, tc.want)
			}
		})
	}
}

func TestResourceKeysAndResources(t *testing.T) {
	zoneKey := func(id string) string { return "com.cloudflare.api.account.zone." + id }

	for _, tc := range []struct {
		name  string
		scope ChildTokenScope
		acct  string
		want  []string
		err   string
	}{
		{"account", WholeAccountScope{}, keyTestAcct, []string{"com.cloudflare.api.account." + keyTestAcct}, ""},
		{"zone", ZoneScope{ZoneID: keyTestZone}, "", []string{zoneKey(keyTestZone)}, ""},
		{"bucket", R2BucketScope{Bucket: "logs-bucket"}, keyTestAcct, []string{"com.cloudflare.edge.r2.bucket." + keyTestAcct + "_default_logs-bucket"}, ""},
		{
			"zones, in order, account ignored",
			ZonesScope{ZoneIDs: []string{keyTestZone3, keyTestZone, keyTestZone2}}, "",
			[]string{zoneKey(keyTestZone3), zoneKey(keyTestZone), zoneKey(keyTestZone2)}, "",
		},
		{"zones empty", ZonesScope{ZoneIDs: []string{}}, keyTestAcct, nil, "at least one zone id"},
		{"zones nil", ZonesScope{}, keyTestAcct, nil, "at least one zone id"},
		{"zones duplicate", ZonesScope{ZoneIDs: []string{keyTestZone, keyTestZone2, keyTestZone}}, "", nil, `zoneIds[2] "` + keyTestZone + `" is listed twice`},
		{"zones bad id", ZonesScope{ZoneIDs: []string{keyTestZone, "NOT-A-ZONE"}}, "", nil, `zoneIds[1] "NOT-A-ZONE" must be a 32-character lowercase hex string`},
		{"zones upper case id", ZonesScope{ZoneIDs: []string{strings.ToUpper(keyTestZone)}}, "", nil, "32-character lowercase hex"},
		{"zones empty id", ZonesScope{ZoneIDs: []string{""}}, "", nil, "32-character lowercase hex"},
		{"account without id", WholeAccountScope{}, "", nil, "accountID is required"},
		{"nil", nil, keyTestAcct, nil, "unset"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			keys, err := ResourceKeys(tc.scope, tc.acct)
			res, resErr := Resources(tc.scope, tc.acct)

			if tc.err != "" {
				require.Error(t, err)
				assert.Contains(t, err.Error(), tc.err)
				require.Error(t, resErr)
				assert.Equal(t, err.Error(), resErr.Error(), "Resources refuses what ResourceKeys refuses")

				return
			}

			require.NoError(t, err)
			require.NoError(t, resErr)
			assert.Equal(t, tc.want, keys)

			want := map[string]string{}
			for _, k := range tc.want {
				want[k] = "*"
			}

			assert.Equal(t, want, res)
		})
	}
}

// Resources marshals, for every single-resource scope, to the very bytes the
// {key: "*"} map written from ResourceKey did before ResourceKeys existed,
// and a ZonesScope to one sorted key per zone.
func TestResourcesJSONBytes(t *testing.T) {
	for _, tc := range []struct {
		name  string
		scope ChildTokenScope
		want  string
	}{
		{"account", WholeAccountScope{}, `{"com.cloudflare.api.account.` + keyTestAcct + `":"*"}`},
		{"zone", ZoneScope{ZoneID: keyTestZone}, `{"com.cloudflare.api.account.zone.` + keyTestZone + `":"*"}`},
		{"bucket", R2BucketScope{Bucket: "logs-bucket", Jurisdiction: "eu"}, `{"com.cloudflare.edge.r2.bucket.` + keyTestAcct + `_eu_logs-bucket":"*"}`},
		{"zones of one is the zone's bytes", ZonesScope{ZoneIDs: []string{keyTestZone}}, `{"com.cloudflare.api.account.zone.` + keyTestZone + `":"*"}`},
		{
			"zones of three",
			ZonesScope{ZoneIDs: []string{keyTestZone, keyTestZone3, keyTestZone2}},
			`{"com.cloudflare.api.account.zone.` + keyTestZone2 + `":"*",` +
				`"com.cloudflare.api.account.zone.` + keyTestZone3 + `":"*",` +
				`"com.cloudflare.api.account.zone.` + keyTestZone + `":"*"}`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			res, err := Resources(tc.scope, keyTestAcct)
			require.NoError(t, err)

			got, err := json.Marshal(res)
			require.NoError(t, err)
			assert.Equal(t, tc.want, string(got))

			if key, err := ResourceKey(tc.scope, keyTestAcct); err == nil {
				before, err := json.Marshal(map[string]string{key: "*"})
				require.NoError(t, err)
				assert.Equal(t, string(before), string(got), "a single-resource scope renders as it did from ResourceKey")
			}
		})
	}
}
