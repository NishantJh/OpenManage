; Inno Setup script for the OpenManage Windows installer.
; Build: iscc /DAppVersion=1.2.3 /DStageDir=..\..\stage\OpenManage /DOutDir=..\..\dist openmanage.iss
; Design: docs/dev/design/windows-app.md. Never change AppId.
#ifndef AppVersion
  #define AppVersion "0.0.0"
#endif
#ifndef StageDir
  #define StageDir "..\..\stage\OpenManage"
#endif
#ifndef OutDir
  #define OutDir "..\..\dist"
#endif

[Setup]
AppId={{6F0B7A52-3C1D-4E8A-9B47-0D2E5A91C7F3}
AppName=OpenManage
AppVersion={#AppVersion}
AppPublisher=OpenManage
AppPublisherURL=https://github.com/NishantJh/OpenManage
DefaultDirName={autopf}\OpenManage
DefaultGroupName=OpenManage
DisableProgramGroupPage=yes
PrivilegesRequired=admin
ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible
OutputDir={#OutDir}
OutputBaseFilename=OpenManage-v{#AppVersion}-windows-x64-setup
Compression=lzma2
SolidCompression=yes
WizardStyle=modern
UninstallDisplayName=OpenManage
LicenseFile={#StageDir}\LICENSES\AGPL-3.0.txt

[Tasks]
Name: "lan"; Description: "Allow other devices on my network to open OpenManage (Private networks only)"; Flags: unchecked

[Dirs]
Name: "{commonappdata}\OpenManage"

[Files]
Source: "{#StageDir}\*"; DestDir: "{app}"; Flags: recursesubdirs ignoreversion createallsubdirs

[INI]
Filename: "{app}\OpenManage.url"; Section: "InternetShortcut"; Key: "URL"; String: "http://127.0.0.1:8080"

[Icons]
Name: "{group}\Open OpenManage"; Filename: "{app}\OpenManage.url"
Name: "{group}\OpenManage data and logs"; Filename: "{win}\explorer.exe"; Parameters: """{commonappdata}\OpenManage"""
Name: "{group}\Uninstall OpenManage"; Filename: "{uninstallexe}"

[Run]
; Data folder: SYSTEM, Administrators and the service account (NetworkService) only.
Filename: "{sys}\icacls.exe"; Parameters: """{commonappdata}\OpenManage"" /inheritance:r /grant:r *S-1-5-18:(OI)(CI)F *S-1-5-32-544:(OI)(CI)F *S-1-5-20:(OI)(CI)M"; Flags: runhidden; StatusMsg: "Protecting the data folder..."
Filename: "{sys}\netsh.exe"; Parameters: "advfirewall firewall delete rule name=""OpenManage"""; Flags: runhidden
Filename: "{sys}\netsh.exe"; Parameters: "advfirewall firewall add rule name=""OpenManage"" dir=in action=allow program=""{app}\openmanage.exe"" profile=private protocol=TCP localport=8080"; Flags: runhidden; Tasks: lan
Filename: "{app}\openmanage.exe"; Parameters: "service install --listen 0.0.0.0:8080"; Flags: runhidden; Tasks: lan; StatusMsg: "Installing the OpenManage service..."
Filename: "{app}\openmanage.exe"; Parameters: "service install"; Flags: runhidden; Tasks: not lan; StatusMsg: "Installing the OpenManage service..."
Filename: "{sys}\sc.exe"; Parameters: "start OpenManage"; Flags: runhidden; StatusMsg: "Starting OpenManage..."
; Wait until the app answers (first start creates the database), then open the browser.
Filename: "{sys}\WindowsPowerShell\v1.0\powershell.exe"; Parameters: "-NoProfile -WindowStyle Hidden -Command ""for($i=0;$i -lt 120;$i++){try{Invoke-WebRequest -UseBasicParsing http://127.0.0.1:8080/api/healthz -TimeoutSec 2 | Out-Null;break}catch{Start-Sleep 1}};Start-Process http://127.0.0.1:8080"""; Description: "Open OpenManage in my browser"; Flags: postinstall skipifsilent nowait runhidden

[UninstallRun]
Filename: "{app}\openmanage.exe"; Parameters: "service uninstall"; Flags: runhidden; RunOnceId: "RemoveService"
Filename: "{sys}\netsh.exe"; Parameters: "advfirewall firewall delete rule name=""OpenManage"""; Flags: runhidden; RunOnceId: "RemoveFirewall"

[Code]
// Upgrade: stop and remove the old service first, so its files can be replaced.
function PrepareToInstall(var NeedsRestart: Boolean): String;
var
  OldExe: String;
  Code: Integer;
begin
  Result := '';
  OldExe := ExpandConstant('{app}\openmanage.exe');
  if FileExists(OldExe) then
    Exec(OldExe, 'service uninstall', '', SW_HIDE, ewWaitUntilTerminated, Code);
end;

// Uninstall never deletes the data folder unless the user says so. Silent uninstalls keep it.
procedure CurUninstallStepChanged(CurUninstallStep: TUninstallStep);
begin
  if (CurUninstallStep = usPostUninstall) and (not UninstallSilent) then
    if MsgBox('Also delete my OpenManage data (database, encryption key and logs)?' + #13#10 + #13#10 +
              'This cannot be undone. Choose No to keep it for a later install.',
              mbConfirmation, MB_YESNO or MB_DEFBUTTON2) = IDYES then
      DelTree(ExpandConstant('{commonappdata}\OpenManage'), True, True, True);
end;
