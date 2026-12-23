; Inno Setup 6 script for Blocker (Windows)
; Compiled by scripts/package-windows.ps1 or:
;   ISCC.exe /DAppVersion=1.0.0 /DSourceDir=build.noindex\win-stage /DOutputDir=. deploy\windows\blocker.iss

#ifndef AppVersion
  #define AppVersion "1.0.0"
#endif
#ifndef SourceDir
  #define SourceDir "..\..\build.noindex\win-stage"
#endif
#ifndef OutputDir
  #define OutputDir "..\.."
#endif

[Setup]
AppId={{7B6E3A4C-5C91-4B2E-9F60-2E92B1D5A042}
AppName=Blocker
AppVersion={#AppVersion}
AppPublisher=Blocker DNS
DefaultDirName={autopf}\Blocker
DefaultGroupName=Blocker
DisableProgramGroupPage=yes
PrivilegesRequired=admin
ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible
Compression=lzma2/ultra64
SolidCompression=yes
WizardStyle=modern
OutputDir={#OutputDir}
OutputBaseFilename=BlockerInstaller-windows-amd64
SetupIconFile={#SourceDir}\blocker.ico
UninstallDisplayIcon={app}\blocker-client.exe
UninstallDisplayName=Blocker DNS Filter
CloseApplications=yes
CloseApplicationsFilter=blocker-client.exe,blockerd.exe

[Languages]
Name: "english"; MessagesFile: "compiler:Default.isl"

[Tasks]
Name: "desktopicon"; Description: "{cm:CreateDesktopIcon}"; GroupDescription: "{cm:AdditionalIcons}"; Flags: unchecked

[Files]
Source: "{#SourceDir}\blocker-client.exe"; DestDir: "{app}"; Flags: ignoreversion
Source: "{#SourceDir}\blockerd.exe"; DestDir: "{app}"; Flags: ignoreversion
Source: "{#SourceDir}\blocker.ico"; DestDir: "{app}"; Flags: ignoreversion
Source: "{#SourceDir}\postinstall-windows.ps1"; DestDir: "{app}"; Flags: ignoreversion
Source: "{#SourceDir}\uninstall-windows.ps1"; DestDir: "{app}"; Flags: ignoreversion

[Icons]
Name: "{autoprograms}\Blocker"; Filename: "{app}\blocker-client.exe"; IconFilename: "{app}\blocker.ico"
Name: "{autodesktop}\Blocker"; Filename: "{app}\blocker-client.exe"; IconFilename: "{app}\blocker.ico"; Tasks: desktopicon

[Run]
Filename: "powershell.exe"; Parameters: "-NoProfile -ExecutionPolicy Bypass -File ""{app}\postinstall-windows.ps1"" -AppDir ""{app}"""; StatusMsg: "Installing and starting Blocker DNS service..."; Flags: runhidden waituntilterminated
Filename: "{app}\blocker-client.exe"; Description: "{cm:LaunchProgram,Blocker}"; Flags: nowait postinstall skipifsilent runasoriginaluser

[UninstallRun]
Filename: "powershell.exe"; Parameters: "-NoProfile -ExecutionPolicy Bypass -File ""{app}\uninstall-windows.ps1"" -RestoreOnly"; RunOnceId: "BlockerRestoreSystemDefaults"; Flags: runhidden waituntilterminated
