package prodevices

import (
	"errors"
	"slices"
	"testing"

	"github.com/aireply/ai-reply-back-end/internal/domain"
)

// One unlimited purchase serves one device of the platform it was bought
// for: an App Store iOS purchase an iPhone or iPad, a Google Play purchase an
// Android phone, a Mac App Store purchase its Mac, a website purchase one
// computer of either desktop platform.
func TestStoreSlotsFollowThePurchasePlatform(t *testing.T) {
	ios := domain.StoreUnlimitedAccess{Platform: domain.PlatformIOS, SubscriptionID: "apple-root"}
	android := domain.StoreUnlimitedAccess{Platform: domain.PlatformAndroid, SubscriptionID: "play"}
	mac := domain.StoreUnlimitedAccess{Platform: domain.PlatformMacOS, SubscriptionID: "mac-root"}
	web := domain.StoreUnlimitedAccess{Platform: domain.PlatformWeb, SubscriptionID: "bank"}
	for _, tc := range []struct {
		name      string
		purchases []domain.StoreUnlimitedAccess
		platform  string
		slots     []string
		ambiguous bool
	}{
		{"ios on iphone", []domain.StoreUnlimitedAccess{ios}, "ios", []string{"ios"}, false},
		{"ios on ipad", []domain.StoreUnlimitedAccess{ios}, "ipados", []string{"ios"}, false},
		{"ios on android", []domain.StoreUnlimitedAccess{ios}, "android", nil, false},
		{"ios on mac", []domain.StoreUnlimitedAccess{ios}, "macos", nil, false},
		{"play on android", []domain.StoreUnlimitedAccess{android}, "android", []string{"android"}, false},
		{"play on windows", []domain.StoreUnlimitedAccess{android}, "windows", nil, false},
		{"website on mac", []domain.StoreUnlimitedAccess{web}, "macos", []string{domain.ProSlotWebDesktop}, false},
		{"website on windows", []domain.StoreUnlimitedAccess{web}, "windows", []string{domain.ProSlotWebDesktop}, false},
		{"website on iphone", []domain.StoreUnlimitedAccess{web}, "ios", nil, false},
		{"website on android", []domain.StoreUnlimitedAccess{web}, "android", nil, false},
		{"two website periods hold one computer", []domain.StoreUnlimitedAccess{web, web}, "windows", []string{domain.ProSlotWebDesktop}, false},
		{"mac store on mac", []domain.StoreUnlimitedAccess{mac}, "macos", []string{domain.ProSlotMacStorePrefix + "mac-root"}, false},
		{"mac store on windows", []domain.StoreUnlimitedAccess{mac}, "windows", nil, false},
		{"mac store and website on mac", []domain.StoreUnlimitedAccess{mac, web}, "macos", []string{"macos:mac-root", "web"}, false},
		{"everything on android", []domain.StoreUnlimitedAccess{ios, mac, web, android}, "android", []string{"android"}, false},
		{"unidentified apple record", []domain.StoreUnlimitedAccess{{Platform: "", SubscriptionID: "old"}}, "android", nil, true},
		{"mac record without its transaction", []domain.StoreUnlimitedAccess{{Platform: domain.PlatformMacOS}}, "macos", nil, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			slots, ambiguous := storeSlots(domain.Entitlement{StoreUnlimited: tc.purchases}, tc.platform)
			if !slices.Equal(slots, tc.slots) || ambiguous != tc.ambiguous {
				t.Fatalf("slots %q ambiguous %v, want %q %v", slots, ambiguous, tc.slots, tc.ambiguous)
			}
		})
	}
	if !macStoreSlot([]string{"web", "macos:root"}) || macStoreSlot([]string{"web", "ios"}) {
		t.Fatal("a Mac App Store slot is the one with its prefix")
	}
}

func TestPlatformRefusalNamesWherePurchasesWork(t *testing.T) {
	ent := domain.Entitlement{StoreUnlimited: []domain.StoreUnlimitedAccess{
		{Platform: domain.PlatformIOS}, {Platform: domain.PlatformWeb}, {Platform: domain.PlatformIOS},
		{Platform: ""}, {Platform: domain.PlatformAndroid}, {Platform: domain.PlatformMacOS, SubscriptionID: "m"},
	}}
	if got := purchasePlatforms(ent); !slices.Equal(got, []string{"ios", "desktop", "android", "macos"}) {
		t.Fatalf("platforms %q", got)
	}
	if got := purchasePlatforms(domain.Entitlement{}); got == nil || len(got) != 0 {
		t.Fatalf("no purchase is an empty list, never null in JSON: %#v", got)
	}
	var err error = &PlatformError{Platforms: []string{"ios"}}
	if !errors.Is(err, domain.ErrProPlatformMismatch) || errors.Is(err, domain.ErrProDeviceLimit) {
		t.Fatal("a platform refusal is a mismatch, not a device limit")
	}
	details := err.(*PlatformError).Details()
	if details["reason"] != PlatformReason || !slices.Equal(details["pro_platforms"].([]string), []string{"ios"}) {
		t.Fatalf("details %v", details)
	}
}
