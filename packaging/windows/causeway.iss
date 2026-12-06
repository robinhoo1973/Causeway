#ifndef AppVersion
  #define AppVersion "0.1.0"
#endif
#ifndef BuildNumber
  #define BuildNumber "1"
#endif
#ifndef SourceDir
  #define SourceDir "."
#endif
#ifndef OutputDir
  #define OutputDir "dist"
#endif
#ifndef OutputBaseFilename
  #define OutputBaseFilename "causeway-setup"
#endif
#ifndef IconFile
  #define IconFile "packaging\icons\causeway.ico"
#endif

[Setup]
AppId={{C4A5E8D2-2D4A-4F4F-9E44-3C7D2B93A771}
AppName=Causeway
AppVersion={#AppVersion}
AppVerName=Causeway {#AppVersion}-r{#BuildNumber}
AppPublisher=Causeway
AppPublisherURL=https://github.com/robinhoo1973/Causeway
AppSupportURL=https://github.com/robinhoo1973/Causeway/issues
DefaultDirName={autopf}\Causeway
DefaultGroupName=Causeway
DisableProgramGroupPage=yes
PrivilegesRequired=lowest
PrivilegesRequiredOverridesAllowed=dialog
OutputDir={#OutputDir}
OutputBaseFilename={#OutputBaseFilename}
SetupIconFile={#IconFile}
Compression=lzma2
SolidCompression=yes
WizardStyle=modern
ChangesEnvironment=yes
UninstallDisplayIcon={app}\causeway.exe
CloseApplications=yes
RestartApplications=no
SetupLogging=yes
VersionInfoVersion={#AppVersion}.0
VersionInfoProductName=Causeway
VersionInfoDescription=Causeway installer

[Languages]
Name: "english"; MessagesFile: "compiler:Default.isl"

[Tasks]
Name: "desktopicon"; Description: "创建桌面快捷方式"; GroupDescription: "附加任务:"; Flags: unchecked

[Files]
Source: "{#SourceDir}\causeway.exe"; DestDir: "{app}"; Flags: ignoreversion
Source: "{#SourceDir}\build-info.json"; DestDir: "{app}"; Flags: ignoreversion
Source: "{#SourceDir}\README.md"; DestDir: "{app}"; Flags: ignoreversion
Source: "{#SourceDir}\LICENSE"; DestDir: "{app}"; Flags: ignoreversion
Source: "{#SourceDir}\NOTICE.md"; DestDir: "{app}"; Flags: ignoreversion
Source: "{#SourceDir}\LICENSE-CausewaySans.txt"; DestDir: "{app}"; Flags: ignoreversion

[Icons]
Name: "{group}\Causeway"; Filename: "{app}\causeway.exe"; Parameters: "gui"; WorkingDir: "{app}"
Name: "{autodesktop}\Causeway"; Filename: "{app}\causeway.exe"; Parameters: "gui"; WorkingDir: "{app}"; Tasks: desktopicon

[Registry]
Root: HKA; Subkey: "Environment"; ValueType: expandsz; ValueName: "Path"; ValueData: "{olddata};{app}"; Check: NeedsAddPath(ExpandConstant('{app}'))

[Run]
Filename: "{app}\causeway.exe"; Parameters: "gui"; Description: "启动 Causeway"; Flags: nowait postinstall skipifsilent

[Code]
function NeedsAddPath(Param: string): boolean;
var
  OrigPath: string;
begin
  if not RegQueryStringValue(HKA, 'Environment', 'Path', OrigPath) then
  begin
    Result := True;
    exit;
  end;
  Result := Pos(';' + Uppercase(Param) + ';', ';' + Uppercase(OrigPath) + ';') = 0;
end;
