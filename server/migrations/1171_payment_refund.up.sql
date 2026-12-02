-- payment_refund: the record of a refund of a paid order. The system never moves money:
-- staff send the refund through the bank, then record it here with the reference of that
-- transfer. A row starts as recorded and ends as completed or canceled.
-- No primary key and no foreign keys: the unique index on id is migration 1172 and the
-- index on order_id is 1173. The order, its staff members and the amounts are validated by
-- the platform. reason is what staff wrote; the audit trail never copies it, because free
-- text can hold bank details.
CREATE TABLE IF NOT EXISTS payment_refund (
    id uuid NOT NULL DEFAULT gen_random_uuid(),
    order_id uuid NOT NULL,
    amount bigint NOT NULL CHECK (amount > 0),
    currency text NOT NULL,
    status text NOT NULL CHECK (status IN ('recorded', 'completed', 'canceled')),
    reason text NOT NULL CHECK (btrim(reason) <> ''),
    external_ref text NOT NULL DEFAULT '',
    recorded_by text NOT NULL DEFAULT '',
    completed_by text NOT NULL DEFAULT '',
    canceled_by text NOT NULL DEFAULT '',
    recorded_at timestamptz NOT NULL DEFAULT now(),
    completed_at timestamptz,
    canceled_at timestamptz,
    created_at timestamptz NOT NULL DEFAULT now()
);
