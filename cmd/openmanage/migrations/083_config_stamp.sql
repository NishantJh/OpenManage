-- Outside-change check (docs/device-data.md S3): digest of the device's /etc/config file names,
-- modification times and sizes, as last read by the status poll. No file content.
ALTER TABLE devices ADD COLUMN IF NOT EXISTS config_stamp TEXT NOT NULL DEFAULT '';
