package config

// StoreReports uses dedicated read-only credentials. Reporting must stay
// independent of sign-in, purchases, notifications and their startup checks.
type StoreReports struct {
	PlayBucket, PlayPackage, PlayEmail, PlayKey                string
	AppleIssuer, AppleKeyID, AppleKey, AppleVendor, AppleAppID string
}

func storeReportsFromEnv() StoreReports {
	r := StoreReports{
		PlayBucket:  str("REPORTS_PLAY_BUCKET", ""),
		PlayPackage: str("GOOGLE_PLAY_PACKAGE_NAME", "kz.yerek.aireply"),
		AppleIssuer: str("REPORTS_APPLE_ISSUER_ID", ""),
		AppleKeyID:  str("REPORTS_APPLE_KEY_ID", ""),
		AppleKey:    PEM(str("REPORTS_APPLE_PRIVATE_KEY", "")),
		AppleVendor: str("REPORTS_APPLE_VENDOR_NUMBER", ""),
		AppleAppID:  str("REPORTS_APPLE_APP_ID", "6818570150"),
	}
	if r.PlayBucket != "" {
		if path := str("REPORTS_PLAY_SERVICE_ACCOUNT_FILE", ""); path != "" {
			// A missing or invalid key disables just this source. The dashboard
			// distinguishes invalid configuration from a disconnected source.
			account, _ := readGoogleServiceAccount(path, "REPORTS_PLAY_SERVICE_ACCOUNT_FILE", false)
			r.PlayEmail, r.PlayKey = account.ClientEmail, account.PrivateKey
		} else {
			r.PlayEmail = str("REPORTS_PLAY_CLIENT_EMAIL", "")
			r.PlayKey = PEM(str("REPORTS_PLAY_PRIVATE_KEY", ""))
		}
	}
	return r
}
