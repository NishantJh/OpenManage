-- The frequency (MHz) of the interface each client was on at the last poll, from the same
-- hostapd answer that lists the client. Rolling back only loses the shown channel.
ALTER TABLE wifi_client_state ADD COLUMN IF NOT EXISTS freq_mhz INTEGER;
