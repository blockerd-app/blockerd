; NSIS installer script for Blocker (Windows x64)
; Can be compiled directly on macOS/Linux (`brew install makensis`) or Windows:
;   makensis -DAPP_VERSION=1.0.0 -DSOURCE_DIR=build.noindex/win-stage -DOUT_FILE=BlockerInstaller-windows-amd64.exe deploy/windows/blocker.nsi

!include "MUI2.nsh"
!include "x64.nsh"

!ifndef APP_VERSION
  !define APP_VERSION "1.0.0"
!endif
!ifndef SOURCE_DIR
  !define SOURCE_DIR "..\..\build.noindex\win-stage"
!endif
!ifndef OUT_FILE
  !define OUT_FILE "..\..\BlockerInstaller-windows-amd64.exe"
!endif

Name "Blocker ${APP_VERSION}"
OutFile "${OUT_FILE}"
InstallDir "$PROGRAMFILES64\Blocker"
InstallDirRegKey HKLM "Software\Blocker" "InstallDir"
RequestExecutionLevel admin
Unicode True
SetCompressor /SOLID lzma

!define MUI_ICON "${SOURCE_DIR}\blocker.ico"
!define MUI_UNICON "${SOURCE_DIR}\blocker.ico"
!define MUI_ABORTWARNING
!define MUI_FINISHPAGE_RUN "$INSTDIR\blocker-client.exe"
!define MUI_FINISHPAGE_RUN_TEXT "Launch Blocker"

!insertmacro MUI_PAGE_WELCOME
!insertmacro MUI_PAGE_DIRECTORY
!insertmacro MUI_PAGE_INSTFILES
!insertmacro MUI_PAGE_FINISH

!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES

!insertmacro MUI_LANGUAGE "English"

Section "Blocker App & DNS Service" SecMain
  SectionIn RO
  SetOutPath "$INSTDIR"

  ; Stop running desktop app before replacing files
  nsExec::ExecToLog 'taskkill /F /IM blocker-client.exe'

  File "${SOURCE_DIR}\blocker-client.exe"
  File "${SOURCE_DIR}\blockerd.exe"
  File "${SOURCE_DIR}\blocker.ico"
  File "${SOURCE_DIR}\postinstall-windows.ps1"
  File "${SOURCE_DIR}\uninstall-windows.ps1"

  WriteUninstaller "$INSTDIR\Uninstall.exe"

  ; Start Menu & Desktop shortcuts
  CreateDirectory "$SMPROGRAMS\Blocker"
  CreateShortcut "$SMPROGRAMS\Blocker\Blocker.lnk" "$INSTDIR\blocker-client.exe" "" "$INSTDIR\blocker.ico"
  CreateShortcut "$SMPROGRAMS\Blocker\Uninstall Blocker.lnk" "$INSTDIR\Uninstall.exe" "" "$INSTDIR\blocker.ico"
  CreateShortcut "$DESKTOP\Blocker.lnk" "$INSTDIR\blocker-client.exe" "" "$INSTDIR\blocker.ico"

  ; Register in Windows Settings -> Installed Apps
  WriteRegStr HKLM "Software\Blocker" "InstallDir" "$INSTDIR"
  WriteRegStr HKLM "Software\Microsoft\Windows\CurrentVersion\Uninstall\Blocker" "DisplayName" "Blocker DNS Filter"
  WriteRegStr HKLM "Software\Microsoft\Windows\CurrentVersion\Uninstall\Blocker" "DisplayVersion" "${APP_VERSION}"
  WriteRegStr HKLM "Software\Microsoft\Windows\CurrentVersion\Uninstall\Blocker" "Publisher" "Blocker DNS"
  WriteRegStr HKLM "Software\Microsoft\Windows\CurrentVersion\Uninstall\Blocker" "DisplayIcon" "$INSTDIR\blocker.ico"
  WriteRegStr HKLM "Software\Microsoft\Windows\CurrentVersion\Uninstall\Blocker" "UninstallString" '"$INSTDIR\Uninstall.exe"'
  WriteRegDWORD HKLM "Software\Microsoft\Windows\CurrentVersion\Uninstall\Blocker" "NoModify" 1
  WriteRegDWORD HKLM "Software\Microsoft\Windows\CurrentVersion\Uninstall\Blocker" "NoRepair" 1

  ; Seed config.json (first install only) and install + start blockerd Windows Service
  DetailPrint "Installing and starting Blocker DNS service..."
  nsExec::ExecToLog 'powershell.exe -NoProfile -ExecutionPolicy Bypass -File "$INSTDIR\postinstall-windows.ps1" -AppDir "$INSTDIR"'
SectionEnd

Section "Uninstall"
  ; Revert Windows Service, firewall rules, and automatic DHCP DNS first
  DetailPrint "Restoring system DNS and stopping Blocker service..."
  nsExec::ExecToLog 'powershell.exe -NoProfile -ExecutionPolicy Bypass -File "$INSTDIR\uninstall-windows.ps1" -RestoreOnly'

  Delete "$DESKTOP\Blocker.lnk"
  RMDir /r "$SMPROGRAMS\Blocker"

  Delete "$INSTDIR\blocker-client.exe"
  Delete "$INSTDIR\blockerd.exe"
  Delete "$INSTDIR\blocker.ico"
  Delete "$INSTDIR\postinstall-windows.ps1"
  Delete "$INSTDIR\uninstall-windows.ps1"
  Delete "$INSTDIR\Uninstall.exe"
  RMDir "$INSTDIR"

  DeleteRegKey HKLM "Software\Microsoft\Windows\CurrentVersion\Uninstall\Blocker"
  DeleteRegKey HKLM "Software\Blocker"
SectionEnd
