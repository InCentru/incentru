; Copyright 2026 The InCentru owners
; SPDX-License-Identifier: Apache-2.0
;
; The InCentru setup for Windows. It installs for the current user only, with no administrator
; rights, into %LOCALAPPDATA%\Programs\InCentru, and adds InCentru to the Start menu, the user's
; PATH and Apps & features. Build it with build.sh, which passes:
;   VERSION    the release version, such as 1.2.3
;   VIVERSION  the same as four numbers, such as 1.2.3.0
;   ARCH       amd64 or arm64
;   DIST       the folder holding incentru.exe, incentru-tray.exe, LICENSE and NOTICE
;   OUTFILE    the setup program to write
;   ICON       the InCentru icon, packaging/icons/incentru.ico
;   SIDEBAR    the picture beside the first and last pages, packaging/windows/sidebar.bmp
; and, when they apply:
;   SIGNED           the setup will be signed, so it doesn't explain the warning for unsigned files
;   UNINSTALLER_OUT  where to write a copy of the uninstaller, to be signed
;   UNINSTALLER      the uninstaller to carry instead of the one made here: the signed copy
; /S installs silently with the default choices.

Unicode true
SetCompressor /SOLID lzma
RequestExecutionLevel user
ManifestDPIAware true

!include MUI2.nsh
!include nsDialogs.nsh
!include LogicLib.nsh
!include FileFunc.nsh

!define PRODUCT "InCentru"
!define UNINSTALL_KEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\InCentru"
!define PRIVACY_URL "https://github.com/InCentru/incentru/blob/main/docs/privacy.md"
!define RUN_KEY "Software\Microsoft\Windows\CurrentVersion\Run"
; The Run value the app's Settings switch also writes, with the same command line.
!define RUN_VALUE "incentru-client"
; The app registers its incentru:// links and notification name itself when it starts.
!define LINKS_KEY "Software\Classes\incentru"
!define NOTIFY_KEY "Software\Classes\AppUserModelId\InCentru.App"

Name "${PRODUCT}"
OutFile "${OUTFILE}"
InstallDir "$LOCALAPPDATA\Programs\InCentru"
BrandingText "${PRODUCT} ${VERSION}"

VIProductVersion "${VIVERSION}"
VIAddVersionKey "ProductName" "${PRODUCT}"
VIAddVersionKey "CompanyName" "InCentru"
VIAddVersionKey "FileDescription" "${PRODUCT} setup"
VIAddVersionKey "FileVersion" "${VERSION}"
VIAddVersionKey "ProductVersion" "${VERSION}"
VIAddVersionKey "LegalCopyright" "Licensed under the Apache License 2.0"

; makensis runs this on the uninstaller (%1) before it goes into the setup.
!ifdef UNINSTALLER_OUT
  !uninstfinalize 'cp "%1" "${UNINSTALLER_OUT}"'
!endif
!ifdef UNINSTALLER
  !uninstfinalize 'cp "${UNINSTALLER}" "%1"'
!endif

!define MUI_ICON "${ICON}"
!define MUI_UNICON "${ICON}"
!define MUI_ABORTWARNING
!define MUI_WELCOMEFINISHPAGE_BITMAP "${SIDEBAR}"
!define MUI_UNWELCOMEFINISHPAGE_BITMAP "${SIDEBAR}"

!ifdef SIGNED
  !define WARNING_HELP ""
!else
  !define WARNING_HELP "If Windows SmartScreen stops the setup or the app, click More info, then Run anyway.$\r$\n$\r$\n"
!endif
!define MUI_WELCOMEPAGE_TITLE "Install InCentru"
!define MUI_WELCOMEPAGE_TEXT "InCentru lets your AI tool work on your systems, such as your website or your helpdesk, without seeing their data or your passwords.$\r$\n$\r$\nIt installs for you only and doesn't need an administrator.$\r$\n$\r$\n${WARNING_HELP}Click Next to continue."
!insertmacro MUI_PAGE_WELCOME
!define MUI_LICENSEPAGE_TEXT_TOP "InCentru is free software under the Apache License 2.0."
!define MUI_LICENSEPAGE_BUTTON "&Next >"
!define MUI_LICENSEPAGE_TEXT_BOTTOM "Click Next to continue."
!insertmacro MUI_PAGE_LICENSE "${DIST}\LICENSE"
Page custom OptionsPage OptionsLeave
!insertmacro MUI_PAGE_INSTFILES
!define MUI_FINISHPAGE_TITLE "InCentru is installed"
!define MUI_FINISHPAGE_TEXT "You'll find InCentru in the Start menu, and its icon next to the clock while it runs."
!define MUI_FINISHPAGE_RUN
!define MUI_FINISHPAGE_RUN_TEXT "Open InCentru"
!define MUI_FINISHPAGE_RUN_FUNCTION OpenInCentru
!insertmacro MUI_PAGE_FINISH

!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES
!define MUI_FINISHPAGE_TITLE "InCentru is removed"
!define MUI_FINISHPAGE_TEXT "Your connections and settings are kept, in case you install InCentru again. They are in $APPDATA\incentru; delete that folder to remove them too."
!insertmacro MUI_UNPAGE_FINISH

!insertmacro MUI_LANGUAGE "English"

Var StartAtSignIn
Var DesktopShortcut
Var StartAtSignInBox
Var DesktopShortcutBox

Function .onInit
  StrCpy $StartAtSignIn ${BST_CHECKED}
  StrCpy $DesktopShortcut ${BST_UNCHECKED}
FunctionEnd

Function OptionsPage
  !insertmacro MUI_HEADER_TEXT "Choose how InCentru starts" "You can change these later."
  nsDialogs::Create 1018
  Pop $0
  ${NSD_CreateCheckbox} 0 0 100% 12u "Start InCentru when I sign in"
  Pop $StartAtSignInBox
  ${NSD_SetState} $StartAtSignInBox $StartAtSignIn
  ${NSD_CreateLabel} 12u 14u 95% 20u "So the links your AI tool gives you open straight away. You can turn this off in InCentru's Settings."
  Pop $0
  ${NSD_CreateCheckbox} 0 42u 100% 12u "Add a desktop shortcut"
  Pop $DesktopShortcutBox
  ${NSD_SetState} $DesktopShortcutBox $DesktopShortcut
  ${NSD_CreateLabel} 0 66u 100% 28u "The setup also adds the incentru command to your PATH, so a terminal and your AI tools can run it. Uninstalling InCentru takes it off again."
  Pop $0
  ${NSD_CreateLink} 0 100u 100% 12u "Privacy: what InCentru connects to"
  Pop $0
  SetCtlColors $0 0000EE transparent
  ${NSD_OnClick} $0 OpenPrivacy
  nsDialogs::Show
FunctionEnd

Function OpenPrivacy
  Pop $0
  ExecShell "open" "${PRIVACY_URL}"
FunctionEnd

Function OptionsLeave
  ${NSD_GetState} $StartAtSignInBox $StartAtSignIn
  ${NSD_GetState} $DesktopShortcutBox $DesktopShortcut
FunctionEnd

; StopInCentru quits a running tray, which stops the Client it runs, and then makes sure both
; have stopped. AI tools may be running incentru.exe themselves: the programs are moved aside
; rather than overwritten, which Windows allows while they run.
!macro StopInCentru
  ${If} ${FileExists} "$INSTDIR\incentru-tray.exe"
    ExecWait '"$INSTDIR\incentru-tray.exe" --quit'
    Sleep 2000
    nsExec::Exec 'taskkill /F /IM incentru-tray.exe'
    Pop $0
  ${EndIf}
  ${If} ${FileExists} "$INSTDIR\incentru.exe"
    nsExec::Exec '"$INSTDIR\incentru.exe" client --stop'
    Pop $0
  ${EndIf}
  Delete "$INSTDIR\incentru.exe.old"
  Delete "$INSTDIR\incentru-tray.exe.old"
  Rename "$INSTDIR\incentru.exe" "$INSTDIR\incentru.exe.old"
  Rename "$INSTDIR\incentru-tray.exe" "$INSTDIR\incentru-tray.exe.old"
!macroend

Function OpenInCentru
  Exec '"$INSTDIR\incentru-tray.exe" --open'
FunctionEnd

Section "InCentru"
  SetOutPath "$INSTDIR"
  !insertmacro StopInCentru
  File "${DIST}\incentru.exe"
  File "${DIST}\incentru-tray.exe"
  File "${DIST}\LICENSE"
  File "${DIST}\NOTICE"
  WriteUninstaller "$INSTDIR\uninstall.exe"

  CreateShortcut "$SMPROGRAMS\InCentru.lnk" "$INSTDIR\incentru-tray.exe" "--open" "$INSTDIR\incentru-tray.exe" 0
  ${If} $DesktopShortcut == ${BST_CHECKED}
    CreateShortcut "$DESKTOP\InCentru.lnk" "$INSTDIR\incentru-tray.exe" "--open" "$INSTDIR\incentru-tray.exe" 0
  ${EndIf}
  ${If} $StartAtSignIn == ${BST_CHECKED}
    WriteRegStr HKCU "${RUN_KEY}" "${RUN_VALUE}" '"$INSTDIR\incentru-tray.exe" --background'
  ${Else}
    DeleteRegValue HKCU "${RUN_KEY}" "${RUN_VALUE}"
  ${EndIf}

  ; The user's PATH, so `incentru` works in a terminal and AI tools find it. PowerShell edits it
  ; without the length limit of NSIS strings and tells open programs about the change. The folder
  ; reaches it in an environment variable, so no character in it needs quoting.
  System::Call 'Kernel32::SetEnvironmentVariable(t "INCENTRU_INSTDIR", t "$INSTDIR") i'
  nsExec::Exec `powershell -NoProfile -NonInteractive -ExecutionPolicy Bypass -Command "$$d=$$env:INCENTRU_INSTDIR; $$p=[Environment]::GetEnvironmentVariable('Path','User'); if (-not $$p) { $$p='' }; if (-not (($$p -split ';') -contains $$d)) { [Environment]::SetEnvironmentVariable('Path', (($$p.TrimEnd(';'), $$d) -join ';').TrimStart(';'), 'User') }"`
  Pop $0

  WriteRegStr HKCU "${UNINSTALL_KEY}" "DisplayName" "${PRODUCT}"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "DisplayVersion" "${VERSION}"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "Publisher" "InCentru"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "DisplayIcon" "$INSTDIR\incentru-tray.exe"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "InstallLocation" "$INSTDIR"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "URLInfoAbout" "https://github.com/InCentru/incentru"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "UninstallString" '"$INSTDIR\uninstall.exe"'
  WriteRegStr HKCU "${UNINSTALL_KEY}" "QuietUninstallString" '"$INSTDIR\uninstall.exe" /S'
  WriteRegDWORD HKCU "${UNINSTALL_KEY}" "NoModify" 1
  WriteRegDWORD HKCU "${UNINSTALL_KEY}" "NoRepair" 1
  ${GetSize} "$INSTDIR" "/S=0K" $0 $1 $2
  WriteRegDWORD HKCU "${UNINSTALL_KEY}" "EstimatedSize" $0
SectionEnd

Section "Uninstall"
  !insertmacro StopInCentru
  Delete "$INSTDIR\incentru.exe.old"
  Delete "$INSTDIR\incentru-tray.exe.old"
  Delete "$INSTDIR\LICENSE"
  Delete "$INSTDIR\NOTICE"
  Delete "$INSTDIR\uninstall.exe"
  RMDir "$INSTDIR"
  ; A program an AI tool still runs is removed when Windows restarts.
  ${If} ${FileExists} "$INSTDIR\*.*"
    Delete /REBOOTOK "$INSTDIR\incentru.exe.old"
    RMDir /REBOOTOK "$INSTDIR"
  ${EndIf}
  Delete "$SMPROGRAMS\InCentru.lnk"
  Delete "$DESKTOP\InCentru.lnk"
  DeleteRegValue HKCU "${RUN_KEY}" "${RUN_VALUE}"
  DeleteRegKey HKCU "${LINKS_KEY}"
  DeleteRegKey HKCU "${NOTIFY_KEY}"
  ; The app's window position and its pages' data go; the connections and settings stay.
  Delete "$APPDATA\incentru\desktop.json"
  Delete "$APPDATA\incentru\window.json"
  RMDir /r "$APPDATA\incentru\webview"
  System::Call 'Kernel32::SetEnvironmentVariable(t "INCENTRU_INSTDIR", t "$INSTDIR") i'
  nsExec::Exec `powershell -NoProfile -NonInteractive -ExecutionPolicy Bypass -Command "$$d=$$env:INCENTRU_INSTDIR; $$p=[Environment]::GetEnvironmentVariable('Path','User'); if ($$p) { [Environment]::SetEnvironmentVariable('Path', ((($$p -split ';') | Where-Object { $$_ -and $$_ -ne $$d }) -join ';'), 'User') }"`
  Pop $0
  DeleteRegKey HKCU "${UNINSTALL_KEY}"
SectionEnd
