-- name: InsertCLIDeviceLogin :one
INSERT INTO cli_device_login (device_code_hash, user_code, client_name, expires_at)
VALUES ($1, $2, $3, $4)
RETURNING *;

-- name: GetCLIDeviceLoginByDeviceCodeHash :one
SELECT * FROM cli_device_login
WHERE device_code_hash = $1;

-- name: ApproveCLIDeviceLogin :one
UPDATE cli_device_login
SET status = 'approved', user_id = $2
WHERE user_code = $1
  AND status = 'pending'
  AND expires_at > now()
RETURNING *;

-- name: ConsumeCLIDeviceLogin :one
UPDATE cli_device_login
SET status = 'consumed'
WHERE id = $1
  AND status = 'approved'
RETURNING *;
