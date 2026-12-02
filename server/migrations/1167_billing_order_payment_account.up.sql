-- billing_order_payment_account: the payment account an order's transfer instructions came
-- from, so a later change of account does not silently change the instructions of a pending
-- order. A side table because billing_order is read with SELECT * and RETURNING * by the
-- Delegora server; a new column there breaks every read of an order.
-- An order without a row here uses the instructions from the platform configuration.
-- No foreign key: the platform validates both ids against billing_order and
-- platform_payment_account. The primary key on order_id is the only index.
CREATE TABLE IF NOT EXISTS billing_order_payment_account (
    order_id uuid PRIMARY KEY,
    payment_account_id uuid NOT NULL,
    payment_account_version int NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now()
);
