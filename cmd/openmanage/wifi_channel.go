package main

// wifiBandChannel words the frequency (MHz) hostapd reports for an interface as a band and a
// channel number. Unknown frequencies give "", 0, so nothing is shown for them.
func wifiBandChannel(mhz int) (string, int) {
	switch {
	case mhz >= 2412 && mhz <= 2472:
		return "2.4 GHz", (mhz - 2407) / 5
	case mhz == 2484:
		return "2.4 GHz", 14
	case mhz >= 5160 && mhz <= 5885:
		return "5 GHz", (mhz - 5000) / 5
	case mhz == 5935:
		return "6 GHz", 2
	case mhz >= 5955 && mhz <= 7115:
		return "6 GHz", (mhz - 5950) / 5
	}
	return "", 0
}
