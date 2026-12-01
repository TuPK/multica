CREATE UNIQUE INDEX CONCURRENTLY IF NOT EXISTS cli_device_login_device_code_uidx
    ON cli_device_login (device_code_hash);
