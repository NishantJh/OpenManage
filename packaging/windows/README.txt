OpenManage for Windows (portable)
=================================

1. Unzip this folder somewhere you can write: for example C:\OpenManage or your Documents
   folder. Not Program Files. Use an NTFS drive (not a FAT32 or exFAT USB stick).
2. Double-click openmanage.exe. A console window opens and stays open. Your browser opens
   to the setup page. The one-time setup code is printed in the console.
3. Closing the console window stops OpenManage. It only works while it runs and the PC is awake.

Windows may show "Windows protected your PC" because this build is not code-signed yet. Choose
"More info", then "Run anyway". Compare the file's SHA-256 with SHA256SUMS.txt on the release page.

Your data is in the "data" folder next to openmanage.exe. Back it up, with your recovery key.
To upgrade: close OpenManage, unzip the new version over this folder. "data" is kept.

By default OpenManage listens only on this PC (127.0.0.1:8080). To allow other devices on your
network, set the LISTEN_ADDR environment variable (for example 0.0.0.0:8080) before you start it.
To use your own PostgreSQL instead of the bundled one, set DATABASE_URL.

If Postgres logs access errors, exclude the "data" folder from your antivirus.

Source code (AGPL-3.0): https://github.com/NishantJh/OpenManage
Licences: see the LICENSES folder.
