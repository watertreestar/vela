[Setup]
AppId=LSAP
AppName=LSAP
AppVersion={{version}}
DefaultDirName={{installDir}}
PrivilegesRequired=admin
ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible
Compression=lzma2
SolidCompression=yes
DisableProgramGroupPage=yes
UninstallDisplayName=LSAP {{version}}

[Files]
Source: "components\*"; DestDir: "{app}\components"; Flags: ignoreversion recursesubdirs createallsubdirs
Source: "rendered\*"; DestDir: "{app}\config"; Flags: ignoreversion recursesubdirs createallsubdirs
Source: "lsap-version.txt"; DestDir: "{app}"; Flags: ignoreversion
