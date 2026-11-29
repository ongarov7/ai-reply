-- Keep former device owners and evidence. An empty platform means the
-- historical purchase is unidentified and must keep its existing policy.
ALTER TABLE apple_subscriptions ADD COLUMN platform TEXT NOT NULL DEFAULT ''
    CHECK (platform IN ('', 'ios', 'macos'));

-- These are the shipped iOS-only App Store products accepted by the
-- previous single-bundle verifier. Require their granted purchase record.
UPDATE apple_subscriptions AS s SET platform = 'ios'
WHERE s.product_id IN ('kz.aireply.pro.monthly', 'kz.aireply.pro.yearly')
  AND EXISTS (
      SELECT 1 FROM iap_purchases p
      WHERE p.provider = 'app_store' AND p.user_id = s.user_id
        AND p.transaction_id = s.transaction_id
        AND p.original_transaction_id = s.original_transaction_id
        AND p.store_product_id = s.product_id AND p.status = 'granted'
  );

ALTER TABLE pro_device_authorizations ADD COLUMN slot_key TEXT NOT NULL DEFAULT '';
DROP INDEX idx_pro_device_active_slot;
CREATE UNIQUE INDEX idx_pro_device_active_slot
    ON pro_device_authorizations(user_id, category, slot_key) WHERE revoked_at IS NULL;

CREATE TABLE pro_mac_subscription_devices (
    original_transaction_id TEXT PRIMARY KEY REFERENCES apple_subscriptions(original_transaction_id) ON DELETE CASCADE,
    authorization_id TEXT NOT NULL REFERENCES pro_device_authorizations(id) ON DELETE CASCADE
);
CREATE INDEX idx_pro_mac_subscription_device ON pro_mac_subscription_devices(authorization_id);
