; ตัวติดตั้งสำหรับ Windows สร้างด้วย: go run ./tools/build -installer
; ชื่อและเลขเวอร์ชันมาจาก internal/app/app.go ไม่ต้องแก้ในไฟล์นี้
#ifndef AppName
  #error ให้สร้างด้วย go run ./tools/build -installer
#endif
#if Ver < EncodeVer(7,0,0)
  #error ต้องใช้ Inno Setup 7 ขึ้นไป ดาวน์โหลดที่ jrsoftware.org/isdl.php
#endif

[Setup]
; AppId คือตัวตนของโปรแกรม ใช้ Name จาก app.go เพื่อให้แต่ละโปรเจกต์ไม่ทับกัน
; แจกตัวติดตั้งไปแล้วห้ามเปลี่ยน Name ไม่เช่นนั้นการอัปเดตจะกลายเป็นติดตั้งซ้อนอีกชุด
AppId={#AppName}
AppName={#AppTitle}
AppVersion={#AppVersion}
AppVerName={#AppTitle} {#AppVersion}
; ติดตั้งเฉพาะผู้ใช้คนนี้ (AppData\Local\Programs) ไม่ต้องใช้สิทธิ์ผู้ดูแลเครื่อง
PrivilegesRequired=lowest
DefaultDirName={autopf}\{#AppName}
DisableDirPage=yes
DisableProgramGroupPage=yes
ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible
MinVersion=10.0
OutputDir=..\dist
OutputBaseFilename={#AppName}-Setup
SetupIconFile=..\internal\app\icon.ico
UninstallDisplayIcon={app}\icon.ico
UninstallDisplayName={#AppTitle}
WizardStyle=modern
CloseApplications=yes
RestartApplications=no

[Languages]
Name: "th"; MessagesFile: "compiler:Languages\Thai.isl"

[Tasks]
Name: "startup"; Description: "เปิดโปรแกรมเองทุกครั้งที่เข้าระบบ (อยู่ที่ไอคอนมุมขวาล่าง ไม่เปิดหน้าจอ)"
Name: "desktop"; Description: "สร้างไอคอนบนเดสก์ท็อป"; Flags: unchecked

[InstallDelete]
; ติดตั้งทับแล้วเอาเครื่องหมายถูกออก ต้องเลิกเปิดเองจริง
Type: files; Name: "{userstartup}\{#AppTitle}.lnk"
Type: files; Name: "{userdesktop}\{#AppTitle}.lnk"

[Files]
Source: "..\dist\{#AppName}.exe"; DestDir: "{app}"; Flags: ignoreversion
Source: "..\internal\app\icon.ico"; DestDir: "{app}"; Flags: ignoreversion
Source: "installed.txt"; DestDir: "{app}"; Flags: ignoreversion

[Icons]
Name: "{userprograms}\{#AppTitle}"; Filename: "{app}\{#AppName}.exe"; IconFilename: "{app}\icon.ico"
Name: "{userdesktop}\{#AppTitle}"; Filename: "{app}\{#AppName}.exe"; IconFilename: "{app}\icon.ico"; Tasks: desktop
Name: "{userstartup}\{#AppTitle}"; Filename: "{app}\{#AppName}.exe"; Parameters: "-background"; IconFilename: "{app}\icon.ico"; Tasks: startup

[Run]
Filename: "{app}\{#AppName}.exe"; Description: "เปิดโปรแกรมเลย"; Flags: nowait postinstall skipifsilent

[UninstallRun]
Filename: "{app}\{#AppName}.exe"; Parameters: "-quit"; RunOnceId: "quit"

[Code]
// ปิดโปรแกรมที่เปิดอยู่ให้เรียบร้อยก่อนวางไฟล์ใหม่ทับ
function PrepareToInstall(var NeedsRestart: Boolean): String;
var
  Code: Integer;
begin
  if FileExists(ExpandConstant('{app}\{#AppName}.exe')) then
    Exec(ExpandConstant('{app}\{#AppName}.exe'), '-quit', '', SW_HIDE, ewWaitUntilTerminated, Code);
  Result := '';
end;

procedure CurUninstallStepChanged(Step: TUninstallStep);
var
  Data: String;
begin
  Data := ExpandConstant('{localappdata}\{#AppName}\data');
  if (Step = usPostUninstall) and DirExists(Data) and not UninstallSilent then
    MsgBox('ถอนโปรแกรมแล้ว แต่ข้อมูลและค่าตั้งยังอยู่ที่' + #13#10 + Data + #13#10#13#10 +
      'ติดตั้งใหม่แล้วใช้ต่อได้เลย ถ้าไม่ต้องการแล้วให้ลบโฟลเดอร์นี้เอง', mbInformation, MB_OK);
end;
