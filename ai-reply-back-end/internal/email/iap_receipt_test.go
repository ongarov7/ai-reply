package email_test

import (
	"strings"
	"testing"

	"github.com/aireply/ai-reply-back-end/internal/email"
	"github.com/aireply/ai-reply-back-end/internal/localization"
)

func TestIAPReceiptTemplates(t *testing.T) {
	bundle, err := localization.Load()
	if err != nil {
		t.Fatal(err)
	}
	templates := email.NotificationTemplates{Translate: bundle.T}
	thanks := map[string]string{"en": "Thank you", "kk": "рақмет", "ru": "Спасибо", "uz": "rahmat"}
	for locale, greeting := range thanks {
		t.Run(locale, func(t *testing.T) {
			subjects := make(map[string]bool)
			for _, kind := range []string{"iap_pack_receipt", "iap_monthly_receipt", "iap_yearly_receipt"} {
				params := map[string]string{"product": "Test Product"}
				if kind == "iap_pack_receipt" {
					params["units"] = "37"
				}
				content, err := templates.Render(kind, locale, params)
				if err != nil {
					t.Fatalf("%s: %v", kind, err)
				}
				if subjects[content.Subject] {
					t.Errorf("%s: repeated subject %q", kind, content.Subject)
				}
				subjects[content.Subject] = true
				for _, part := range []string{content.Text, content.HTML} {
					if !strings.Contains(part, greeting) || !strings.Contains(part, params["product"]) || !strings.Contains(part, "Reply AI") {
						t.Errorf("%s: message lacks localized thanks, product or brand", kind)
					}
					if kind == "iap_pack_receipt" && !strings.Contains(part, params["units"]) {
						t.Errorf("%s: message lacks the number of replies", kind)
					}
				}
			}
		})
	}
}
