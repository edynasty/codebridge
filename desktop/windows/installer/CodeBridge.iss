; CodeBridge Windows V2 Installer (Inno Setup 6)
; Built in CI via:
;   ISCC.exe /DMyAppVersion=0.4.3 /DMyAppVersionNumeric=0.4.3.0 /DStageDir=... /DOutputDir=... /DOutputBaseName=CodeBridge_v0.4.3_windows_amd64_setup desktop\windows\installer\CodeBridge.iss

#ifndef MyAppVersion
  #define MyAppVersion "0.4.3"
#endif

#ifndef MyAppVersionNumeric
  #define MyAppVersionNumeric "0.4.3.0"
#endif

#ifndef StageDir
  #define StageDir "..\..\..\dist\windows-stage"
#endif

#ifndef OutputDir
  #define OutputDir "..\..\..\dist"
#endif

#ifndef OutputBaseName
  #define OutputBaseName "CodeBridge_v" + MyAppVersion + "_windows_amd64_setup"
#endif

[Setup]
AppId={{9A3E5D81-2C4B-4F6E-9B18-7F2E3D4C5A61}
AppName=CodeBridge
AppVersion={#MyAppVersion}
AppVerName=CodeBridge {#MyAppVersion}
AppPublisher=CodeBridge
AppPublisherURL=https://github.com/edynasty/codebridge
AppSupportURL=https://github.com/edynasty/codebridge/issues
AppUpdatesURL=https://github.com/edynasty/codebridge/releases
DefaultDirName={autopf}\CodeBridge
DefaultGroupName=CodeBridge
AllowNoIcons=yes
LicenseFile=..\..\..\LICENSE
SetupIconFile=..\assets\CodeBridge.ico
UninstallDisplayIcon={app}\CodeBridge.exe
UninstallDisplayName=CodeBridge
PrivilegesRequired=lowest
PrivilegesRequiredOverridesAllowed=dialog
ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible
Compression=lzma2/ultra64
SolidCompression=yes
WizardStyle=modern
ChangesEnvironment=yes
CloseApplications=yes
CloseApplicationsFilter=*.exe
RestartApplications=no
OutputDir={#OutputDir}
OutputBaseFilename={#OutputBaseName}
VersionInfoVersion={#MyAppVersionNumeric}
VersionInfoProductName=CodeBridge
VersionInfoProductVersion={#MyAppVersion}
VersionInfoDescription=CodeBridge Setup

[Languages]
Name: "english"; MessagesFile: "compiler:Default.isl"

[Tasks]
Name: "desktopicon"; Description: "{cm:CreateDesktopIcon}"; GroupDescription: "{cm:AdditionalIcons}"
Name: "autostart"; Description: "Launch CodeBridge automatically when signing in to Windows"; GroupDescription: "Startup:"; Flags: unchecked
Name: "addtopath"; Description: "Add CodeBridge CLI tools (codebridged.exe) to user PATH"; GroupDescription: "Environment:"

[Files]
Source: "{#StageDir}\CodeBridge.exe"; DestDir: "{app}"; Flags: ignoreversion
Source: "{#StageDir}\codebridged.exe"; DestDir: "{app}"; Flags: ignoreversion
Source: "{#StageDir}\codebridge-client.exe"; DestDir: "{app}"; Flags: ignoreversion
Source: "{#StageDir}\codebridge-manager.exe"; DestDir: "{app}"; Flags: ignoreversion
Source: "{#StageDir}\codebridge-doctor.exe"; DestDir: "{app}"; Flags: ignoreversion
Source: "{#StageDir}\README.md"; DestDir: "{app}"; Flags: ignoreversion
Source: "{#StageDir}\LICENSE"; DestDir: "{app}"; Flags: ignoreversion

[Icons]
Name: "{group}\CodeBridge"; Filename: "{app}\CodeBridge.exe"
Name: "{group}\{cm:UninstallProgram,CodeBridge}"; Filename: "{uninstallexe}"
Name: "{autodesktop}\CodeBridge"; Filename: "{app}\CodeBridge.exe"; Tasks: desktopicon

[Registry]
Root: HKCU; Subkey: "Software\Microsoft\Windows\CurrentVersion\Run"; ValueType: string; ValueName: "CodeBridge"; ValueData: """{app}\CodeBridge.exe"""; Tasks: autostart; Flags: uninsdeletevalue

[Run]
Filename: "{app}\CodeBridge.exe"; Description: "{cm:LaunchProgram,CodeBridge}"; Flags: nowait postinstall skipifsilent

[Code]
const
  EnvKey = 'Environment';
  RunKey = 'Software\Microsoft\Windows\CurrentVersion\Run';

procedure StopCodeBridgeProcesses();
var
  ResultCode: Integer;
begin
  Exec(ExpandConstant('{sys}\taskkill.exe'), '/F /IM CodeBridge.exe', '', SW_HIDE, ewWaitUntilTerminated, ResultCode);
  Exec(ExpandConstant('{sys}\taskkill.exe'), '/F /IM codebridged.exe', '', SW_HIDE, ewWaitUntilTerminated, ResultCode);
end;

function PrepareToInstall(var NeedsRestart: Boolean): String;
begin
  StopCodeBridgeProcesses();
  Result := '';
end;

function InitializeUninstall(): Boolean;
begin
  StopCodeBridgeProcesses();
  Result := True;
end;

function PathContainsEntry(const Paths, Entry: String): Boolean;
var
  UpperPaths, UpperEntry: String;
begin
  UpperPaths := ';' + UpperCase(Paths) + ';';
  UpperEntry := ';' + UpperCase(Entry) + ';';
  Result := Pos(UpperEntry, UpperPaths) > 0;
end;

procedure AddDirToUserPath(const Dir: String);
var
  Paths, CleanDir: String;
begin
  CleanDir := RemoveBackslashUnlessRoot(Dir);
  if not RegQueryStringValue(HKEY_CURRENT_USER, EnvKey, 'Path', Paths) then
    Paths := '';

  if PathContainsEntry(Paths, CleanDir) then
    Exit;

  if (Length(Paths) > 0) and (Paths[Length(Paths)] <> ';') then
    Paths := Paths + ';';
  Paths := Paths + CleanDir;
  RegWriteExpandStringValue(HKEY_CURRENT_USER, EnvKey, 'Path', Paths);
end;

procedure RemoveDirFromUserPath(const Dir: String);
var
  Paths, CleanDir, UpperEntry, Token, NewPaths: String;
  P: Integer;
begin
  CleanDir := RemoveBackslashUnlessRoot(Dir);
  if not RegQueryStringValue(HKEY_CURRENT_USER, EnvKey, 'Path', Paths) then
    Exit;

  UpperEntry := UpperCase(CleanDir);
  NewPaths := '';
  while Length(Paths) > 0 do
  begin
    P := Pos(';', Paths);
    if P = 0 then
    begin
      Token := Paths;
      Paths := '';
    end
    else
    begin
      Token := Copy(Paths, 1, P - 1);
      Delete(Paths, 1, P);
    end;

    if (Length(Token) > 0) and (UpperCase(RemoveBackslashUnlessRoot(Token)) <> UpperEntry) then
    begin
      if Length(NewPaths) > 0 then
        NewPaths := NewPaths + ';';
      NewPaths := NewPaths + Token;
    end;
  end;

  RegWriteExpandStringValue(HKEY_CURRENT_USER, EnvKey, 'Path', NewPaths);
end;

procedure CurStepChanged(CurStep: TSetupStep);
begin
  if (CurStep = ssPostInstall) and WizardIsTaskSelected('addtopath') then
    AddDirToUserPath(ExpandConstant('{app}'));
end;

procedure CurUninstallStepChanged(CurUninstallStep: TUninstallStep);
begin
  if CurUninstallStep = usPostUninstall then
  begin
    RemoveDirFromUserPath(ExpandConstant('{app}'));
    RegDeleteValue(HKEY_CURRENT_USER, RunKey, 'CodeBridge');
  end;
end;
