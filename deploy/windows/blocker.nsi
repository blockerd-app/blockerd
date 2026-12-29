; NSIS installer script for BlockerD (Windows x64)
; Can be compiled directly on macOS/Linux (`brew install makensis`) or Windows:
;   makensis -DAPP_VERSION=1.0.0 -DSOURCE_DIR=build.noindex/win-stage -DOUT_FILE=BlockerD-Installer-windows-amd64.exe deploy/windows/blocker.nsi

!include "MUI2.nsh"
!include "x64.nsh"

!ifndef APP_VERSION
  !define APP_VERSION "1.0.0"
!endif
!ifndef SOURCE_DIR
  !define SOURCE_DIR "..\..\build.noindex\win-stage"
!endif
!ifndef OUT_FILE
  !define OUT_FILE "..\..\BlockerD-Installer-windows-amd64.exe"
!endif

Name "BlockerD ${APP_VERSION}"
OutFile "${OUT_FILE}"
InstallDir "$PROGRAMFILES64\BlockerD"
InstallDirRegKey HKLM "Software\BlockerD" "InstallDir"
RequestExecutionLevel admin
Unicode True
SetCompressor /SOLID lzma

!define MUI_ICON "${SOURCE_DIR}\blockerd.ico"
!define MUI_UNICON "${SOURCE_DIR}\blockerd.ico"
!define MUI_ABORTWARNING
!define MUI_FINISHPAGE_RUN "$INSTDIR\blockerd-client.exe"
!define MUI_FINISHPAGE_RUN_TEXT "Launch BlockerD"

!insertmacro MUI_PAGE_WELCOME
!insertmacro MUI_PAGE_DIRECTORY
!insertmacro MUI_PAGE_INSTFILES
!insertmacro MUI_PAGE_FINISH

!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES

!insertmacro MUI_LANGUAGE "English"

Section "BlockerD App & DNS Service" SecMain
  SectionIn RO
  SetOutPath "$INSTDIR"

  ; Stop running desktop app before replacing files
  nsExec::ExecToLog 'taskkill /F /IM blockerd-client.exe'

  File "${SOURCE_DIR}\blockerd-client.exe"
  File "${SOURCE_DIR}\blockerd.exe"
  File "${SOURCE_DIR}\blockerd.ico"
  File "${SOURCE_DIR}\postinstall-windows.ps1"
  File "${SOURCE_DIR}\uninstall-windows.ps1"

  WriteUninstaller "$INSTDIR\Uninstall.exe"

  ; Start Menu & Desktop shortcuts
  CreateDirectory "$SMPROGRAMS\BlockerD"
  CreateShortcut "$SMPROGRAMS\BlockerD\BlockerD.lnk" "$INSTDIR\blockerd-client.exe" "" "$INSTDIR\blockerd.ico"
  CreateShortcut "$SMPROGRAMS\BlockerD\Uninstall BlockerD.lnk" "$INSTDIR\Uninstall.exe" "" "$INSTDIR\blockerd.ico"
  CreateShortcut "$DESKTOP\BlockerD.lnk" "$INSTDIR\blockerd-client.exe" "" "$INSTDIR\blockerd.ico"

  ; Register in Windows Settings -> Installed Apps
  WriteRegStr HKLM "Software\BlockerD" "InstallDir" "$INSTDIR"
  WriteRegStr HKLM "Software\Microsoft\Windows\CurrentVersion\Uninstall\BlockerD" "DisplayName" "BlockerD DNS Filter"
  WriteRegStr HKLM "Software\Microsoft\Windows\CurrentVersion\Uninstall\BlockerD" "DisplayVersion" "${APP_VERSION}"
  WriteRegStr HKLM "Software\Microsoft\Windows\CurrentVersion\Uninstall\BlockerD" "Publisher" "BlockerD"
  WriteRegStr HKLM "Software\Microsoft\Windows\CurrentVersion\Uninstall\BlockerD" "DisplayIcon" "$INSTDIR\blockerd.ico"
  WriteRegStr HKLM "Software\Microsoft\Windows\CurrentVersion\Uninstall\BlockerD" "UninstallString" '"$INSTDIR\Uninstall.exe"'
  WriteRegDWORD HKLM "Software\Microsoft\Windows\CurrentVersion\Uninstall\BlockerD" "NoModify" 1
  WriteRegDWORD HKLM "Software\Microsoft\Windows\CurrentVersion\Uninstall\BlockerD" "NoRepair" 1

  ; Seed config.json (first install only) and install + start blockerd Windows Service
  DetailPrint "Installing and starting BlockerD DNS service..."
  nsExec::ExecToLog 'powershell.exe -NoProfile -ExecutionPolicy Bypass -File "$INSTDIR\postinstall-windows.ps1" -AppDir "$INSTDIR"'
SectionEnd

Section "Uninstall"
  ; Revert Windows Service, firewall rules, and automatic DHCP DNS first
  DetailPrint "Restoring system DNS and stopping BlockerD service..."
  nsExec::ExecToLog 'powershell.exe -NoProfile -ExecutionPolicy Bypass -File "$INSTDIR\uninstall-windows.ps1" -RestoreOnly'

  Delete "$DESKTOP\BlockerD.lnk"
  RMDir /r "$SMPROGRAMS\BlockerD"

  Delete "$INSTDIR\blockerd-client.exe"
  Delete "$INSTDIR\blockerd.exe"
  Delete "$INSTDIR\blockerd.ico"
  Delete "$INSTDIR\postinstall-windows.ps1"
  Delete "$INSTDIR\uninstall-windows.ps1"
  Delete "$INSTDIR\Uninstall.exe"
  RMDir "$INSTDIR"

  DeleteRegKey HKLM "Software\Microsoft\Windows\CurrentVersion\Uninstall\BlockerD"
  DeleteRegKey HKLM "Software\BlockerD"
SectionEnd
