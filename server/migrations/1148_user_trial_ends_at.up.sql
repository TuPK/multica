-- Trial end of a user account. NULL means the account has no trial (existing
-- accounts, invited members, accounts made by the operator). Public signup sets
-- it to registration time plus 7 days. No index: the trial gate reads the row by
-- primary key, and the extension endpoint reads it by the ids it was given.
ALTER TABLE "user" ADD COLUMN IF NOT EXISTS trial_ends_at TIMESTAMPTZ;
