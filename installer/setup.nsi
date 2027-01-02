Unicode true
RequestExecutionLevel user
!include "MUI2.nsh"
!include "x64.nsh"
!include "Sections.nsh"
!include "FileFunc.nsh"
!include "WordFunc.nsh"

!define APP "Mogger Companion"
!ifdef LOCAL_TEST_ID
; Local smoke tests use a separate folder, mutex and disposable registry keys.
!define APP_DIR "$LOCALAPPDATA\${LOCAL_TEST_ID}"
!define APP_LINK "${APP_DIR}\Mogger Companion.lnk"
!define APP_MUTEX "Local\${LOCAL_TEST_ID}"
!define RUN_KEY "Software\${LOCAL_TEST_ID}\Run"
!define UNINSTALL_KEY "Software\${LOCAL_TEST_ID}\Uninstall"
OutFile "../dist/${LOCAL_TEST_ID}.exe"
!else
!define APP_DIR "$LOCALAPPDATA\MoggerAudit"
!define APP_LINK "$SMPROGRAMS\${APP}.lnk"
!define APP_MUTEX "Local\MoggerAudit"
!define RUN_KEY "Software\Microsoft\Windows\CurrentVersion\Run"
!define UNINSTALL_KEY "Software\Microsoft\Windows\CurrentVersion\Uninstall\MoggerAudit"
OutFile "../dist/MoggerCompanion-Setup.exe"
!endif
!define MUI_ICON "../res/app.ico"
!define MUI_UNICON "../res/app.ico"

Name "${APP}"
InstallDir "${APP_DIR}"
VIProductVersion "${VERSION}.0"
VIAddVersionKey "ProductName" "${APP}"
VIAddVersionKey "FileDescription" "${APP} Setup"
VIAddVersionKey "FileVersion" "${VERSION}"
VIAddVersionKey "ProductVersion" "${VERSION}"
VIAddVersionKey "LegalCopyright" "Mogger"

!define MUI_WELCOMEPAGE_TITLE "Install ${APP} ${VERSION}"
!define MUI_WELCOMEPAGE_TEXT "Setup installs the Windows companion for the Mogger WoW add-on for your account in $INSTDIR.$\r$\n$\r$\nExisting settings and queued records are kept. Before the first sync, the app explains what it sends and asks for permission.$\r$\n$\r$\nQuit any running copy using its icon by the clock before continuing."
!insertmacro MUI_PAGE_WELCOME
!define MUI_COMPONENTSPAGE_TEXT_TOP "Choose whether to start the app when you sign in. You can change this later from its tray menu."
!insertmacro MUI_PAGE_COMPONENTS
!insertmacro MUI_PAGE_INSTFILES
!ifndef LOCAL_TEST_ID
!define MUI_FINISHPAGE_RUN "$INSTDIR\MoggerAudit.exe"
!endif
!insertmacro MUI_PAGE_FINISH
!insertmacro MUI_UNPAGE_CONFIRM
!insertmacro MUI_UNPAGE_INSTFILES
!insertmacro MUI_LANGUAGE "English"

; Share the app's single-instance mutex. Never kill a running sync.
Var AppMutex
!macro LockApp
  System::Call 'kernel32::CreateMutexW(p 0, i 0, w "${APP_MUTEX}") p .r0 ?e'
  Pop $1
  ${If} $0 == 0
  ${OrIf} $1 == 183
    MessageBox MB_OK|MB_ICONEXCLAMATION "Please quit ${APP} from its tray menu and close any other setup windows, then try again." /SD IDOK
    Abort
  ${EndIf}
  StrCpy $AppMutex $0
!macroend

Section "!${APP}" AppSection
  SectionIn RO
  !insertmacro LockApp
  ${GetFileVersion} "$INSTDIR\MoggerAudit.exe" $0
  ${If} $0 != ""
    ${VersionCompare} "$0" "${VERSION}.0" $1
    ${If} $1 == 1
      MessageBox MB_OK|MB_ICONSTOP "A newer version of ${APP} is already installed." /SD IDOK
      Abort
    ${EndIf}
  ${EndIf}
  ClearErrors
  SetOutPath "$INSTDIR"
  IfErrors failed
  File "..\dist\MoggerAudit.exe"
  IfErrors failed
  WriteUninstaller "$INSTDIR\Uninstall.exe"
  CreateShortcut "${APP_LINK}" "$INSTDIR\MoggerAudit.exe"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "DisplayName" "${APP}"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "DisplayVersion" "${VERSION}"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "Publisher" "Mogger"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "InstallLocation" "$INSTDIR"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "DisplayIcon" "$INSTDIR\MoggerAudit.exe"
  WriteRegStr HKCU "${UNINSTALL_KEY}" "UninstallString" '"$INSTDIR\Uninstall.exe"'
  WriteRegDWORD HKCU "${UNINSTALL_KEY}" "NoModify" 1
  WriteRegDWORD HKCU "${UNINSTALL_KEY}" "NoRepair" 1
  IfErrors failed done
  failed:
    MessageBox MB_OK|MB_ICONSTOP "Setup could not install ${APP} for this user." /SD IDOK
    Abort
  done:
SectionEnd

Section /o "Start with Windows" StartupSection
  ClearErrors
  WriteRegStr HKCU "${RUN_KEY}" "MoggerAudit" '"$INSTDIR\MoggerAudit.exe"'
  IfErrors 0 +2
    Abort "Could not enable Start with Windows."
SectionEnd

Section -Finish
  ${IfNot} ${SectionIsSelected} ${StartupSection}
    DeleteRegValue HKCU "${RUN_KEY}" "MoggerAudit"
  ${EndIf}
  System::Call 'kernel32::CloseHandle(p $AppMutex)'
SectionEnd

!insertmacro MUI_FUNCTION_DESCRIPTION_BEGIN
  !insertmacro MUI_DESCRIPTION_TEXT ${AppSection} "Install the app, a Start menu shortcut and an entry in Windows Installed apps."
  !insertmacro MUI_DESCRIPTION_TEXT ${StartupSection} "Run ${APP} in the system tray each time you sign in to Windows."
!insertmacro MUI_FUNCTION_DESCRIPTION_END

Function .onInit
  ${IfNot} ${RunningX64}
    MessageBox MB_OK|MB_ICONSTOP "This version needs 64-bit Windows." /SD IDOK
    Abort
  ${EndIf}
  SetRegView 64
  ; Preserve the original updater path even if /D was passed.
  StrCpy $INSTDIR "${APP_DIR}"
  ReadRegStr $0 HKCU "${RUN_KEY}" "MoggerAudit"
  ${If} $0 != ""
    !insertmacro SelectSection ${StartupSection}
  ${EndIf}
FunctionEnd

Function un.onInit
  SetRegView 64
  StrCpy $INSTDIR "${APP_DIR}"
FunctionEnd

!macro RemoveState name
  Delete "$INSTDIR\${name}.json"
  Delete "$INSTDIR\${name}.json.tmp"
!macroend

Section "Uninstall"
  !insertmacro LockApp
  ClearErrors
  Delete "$INSTDIR\MoggerAudit.exe"
  IfErrors 0 +2
    Abort "Could not remove the program. Quit ${APP} and try again."
  DeleteRegValue HKCU "${RUN_KEY}" "MoggerAudit"
  DeleteRegKey HKCU "${UNINSTALL_KEY}"
  Delete "${APP_LINK}"
  Delete "$INSTDIR\Uninstall.exe"
  Delete "$INSTDIR\MoggerAudit.exe.old"
  Delete "$INSTDIR\MoggerAudit.exe.new"
  Delete "$INSTDIR\update\MoggerAudit-*.exe"
  Delete "$INSTDIR\update\MoggerAudit-*.exe.part"
  RMDir "$INSTDIR\update"
  ; Never remove the tree. Keep user data unless explicitly requested.
  MessageBox MB_YESNO|MB_ICONQUESTION|MB_DEFBUTTON2 "Also delete your settings, access keys, logs and any records waiting to sync?$\r$\n$\r$\nChoose No to keep them in $INSTDIR." /SD IDNO IDNO keep
    !insertmacro RemoveState config
    !insertmacro RemoveState state
    !insertmacro RemoveState bridge
    !insertmacro RemoveState enroll
    !insertmacro RemoveState member
    !insertmacro RemoveState update
    Delete "$INSTDIR\companion.log"
    Delete "$INSTDIR\companion.log.old"
  keep:
  RMDir "$INSTDIR"
SectionEnd
