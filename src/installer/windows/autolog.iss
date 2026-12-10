; gkill_autolog の Windows インストーラー（Inno Setup 6）。
;
; このスクリプトが持つのは画面と、autolog.exe のサブコマンドの呼び出しだけ。何をどの順でするか
; （同じ PC の gkill とつなぐ・確かめる・止める・設定を書く・タスクを登録する・起動する）は
; すべて `autolog setup` / `autolog autostart`（src/autolog/internal/setup・internal/autostart）にあり、テストで固めてある。
; ここに分岐や処理が増えていたら、gkill の ADR-1004 と同じ分け方に反している（src/tools/__tests__/windows_installer.test.mjs が見張る）。
;
; 呼ぶのは次の4つだけ:
;   ファイルを写す前    autolog.exe autostart stop
;   画面を出す前        autolog.exe setup detect（これから入れる版を {tmp} に出して呼ぶ）
;   ファイルを写した後  autolog.exe setup apply --input <ファイル>（パスワードをコマンドラインに載せない）
;   アンインストール    autolog.exe autostart unregister
;
; ビルドは `npm run build_windows_installer`（src/tools/build_windows_installer.mjs）。手で ISCC を叩くときは
;   ISCC.exe /DAppVersion=<版> /DBuildDir=<build/installer の絶対パス> src\installer\windows\autolog.iss
;
; 試験用の隠し引数（この PC の本番と衝突させずに試すため。利用者向けの画面には出さない）:
;   /AUTOLOGHOME=<記録の置き場>  /TASKPREFIX=<タスク名の接頭辞>
;   /GKILLSERVER=<試験用の gkill_server.exe>  /GKILLHOME=<試験用の gkill のホーム>
;   /INPUTFILE=<画面の代わりに使う入力（setup apply の形）。無人で試すとき>
; 設定（setup apply）に失敗したときは終了コード 10 で終わる（ファイルは入っている。直してもう一度入れればよい）
; ほかに Inno 標準の /DIR= /VERYSILENT /SUPPRESSMSGBOXES /LOG=

#ifndef AppVersion
  #define AppVersion "0.0.0-dev"
#endif
#ifndef BuildDir
  #error BuildDir を /DBuildDir=<build/installer の絶対パス> で渡してください
#endif
#define AppIdGuid "{3B7D2E91-5C4A-4F8E-A6D1-9E2B0C7F4A15}"

[Setup]
AppId={{#AppIdGuid}
AppName=gkill_autolog
AppVersion={#AppVersion}
AppVerName=gkill_autolog {#AppVersion}
AppPublisher=gkill_autolog
DefaultDirName={localappdata}\Programs\gkill_autolog
DisableDirPage=auto
DisableProgramGroupPage=yes
PrivilegesRequired=lowest
ArchitecturesAllowed=x64compatible
ArchitecturesInstallIn64BitMode=x64compatible
OutputDir={#BuildDir}\out
OutputBaseFilename=gkill_autolog_setup_{#AppVersion}
SetupIconFile=..\..\autolog\cmd\autolog\assets\autolog.ico
UninstallDisplayIcon={app}\autologw.exe
UninstallDisplayName=gkill_autolog
Compression=lzma2
SolidCompression=yes
WizardStyle=modern
WizardSizePercent=120
; Restart Manager で止めると、常駐はシャットダウンと区別できない（ENDSESSION_CLOSEAPP）。止めるのは autostart stop の役目
CloseApplications=no
RestartApplications=no

[Languages]
Name: "ja"; MessagesFile: "compiler:Languages\Japanese.isl"
Name: "en"; MessagesFile: "compiler:Default.isl"

[CustomMessages]
ja.TypeTitle=インストールの種類
en.TypeTitle=Installation type
ja.TypeDescription=どのように入れるかを選んでください。
en.TypeDescription=Choose how to install.
ja.TypeQuick=クイック（おすすめ。この PC の gkill に端末別の利用者を作って取り込み、ふだんの利用者から見えるようにする。全部の記録を集める）
en.TypeQuick=Quick (recommended: create a per-device user in gkill on this PC, import into it and make it visible from your usual user; collect everything)
ja.TypeCustom=カスタム（つなぐ gkill・取り込み先・集める対象を決める）
en.TypeCustom=Custom (choose the gkill to connect to, where records go, and what to collect)
ja.NoLocalGkill=この PC に gkill が見つかりません。先に gkill を入れるか、「カスタム」で別の PC の gkill を選んでください。
en.NoLocalGkill=gkill was not found on this PC. Install gkill first, or choose "Custom" and connect to gkill on another PC.
ja.TargetTitle=つなぐ gkill
en.TargetTitle=gkill to connect to
ja.TargetDescription=記録を取り込む gkill を選んでください。
en.TargetDescription=Choose the gkill that receives the records.
ja.TargetSamePC=この PC の gkill
en.TargetSamePC=gkill on this PC
ja.TargetRemote=別の PC の gkill（URL とパスワードを入れる）
en.TargetRemote=gkill on another PC (enter its URL and a password)
ja.RemoteTitle=別の PC の gkill
en.RemoteTitle=gkill on another PC
ja.RemoteDescription=つなぐ gkill の URL を入れてください。
en.RemoteDescription=Enter the URL of the gkill to connect to.
ja.RemoteURL=URL（例: https://192.0.2.10:9999）:
en.RemoteURL=URL (for example https://192.0.2.10:9999):
ja.RemoteInsecure=自己署名の証明書を許す（gkill を自己署名の HTTPS で動かしているとき）
en.RemoteInsecure=Allow a self-signed certificate (when gkill runs on HTTPS with a self-signed certificate)
ja.RemoteErrorURL=URL を入れてください。
en.RemoteErrorURL=Enter a URL.
ja.DestTitle=取り込み先
en.DestTitle=Where records go
ja.DestDescription=記録をどの利用者へ取り込むかを選んでください。後から変えると、変えた後に取り込む分から新しい取り込み先へ入ります（取り込み済みの記録は移しません）。
en.DestDescription=Choose which user receives the records. If you change this later, only records imported after the change go to the new destination (already imported records are not moved).
ja.DestAuto=端末別の専用利用者へ（おすすめ。端末ごとに分かれ、ふだんの利用者からは「Auto」で始まる読み取り専用の記録として見える）
en.DestAuto=A separate user per device (recommended: kept apart per device and visible read-only from your usual user under names starting with "Auto")
ja.DestExisting=今ある利用者へ（ふだんの記録と同じ所に並ぶ。その利用者のパスワードが要る）
en.DestExisting=The existing user (shown together with your usual records; requires that user's password)
ja.AdminTitle=gkill の管理者
en.AdminTitle=gkill administrator
ja.AdminDescription=端末別の利用者を作り、ふだんの利用者に読み取り専用の記録を足すため、gkill の管理者で1回だけ入ります。管理者のパスワードは保存しません。
en.AdminDescription=To create the per-device user and add read-only records to your usual user, the installer signs in to gkill once as the administrator. The administrator password is not saved.
ja.AdminDescriptionOptional=設定を変えるだけなら空欄のままで構いません（gkill には触りません）。端末別の利用者を整え直すときだけ入れてください（管理者で1回入り、パスワードは保存しません）。
en.AdminDescriptionOptional=Leave blank if you are only changing settings (gkill is not touched). To set up the per-device user again, sign in once as the administrator (the password is not saved).
ja.AdminUser=管理者の利用者 ID:
en.AdminUser=Administrator user ID:
ja.AdminPassword=管理者のパスワード:
en.AdminPassword=Administrator password:
ja.AdminMainUser=記録を見せる利用者（空なら、gkill にパスワードなしで入る利用者）:
en.AdminMainUser=User who sees the records (blank: the user who signs in to gkill without a password):
ja.AdminReset=管理者のパスワードが分からない（gkill のクイックインストールで入れたとき）。決め直してから入る
en.AdminReset=I do not know the administrator password (gkill was installed with Quick). Reset it, then sign in
ja.AdminResetConfirm=gkill の管理者のパスワードを、誰も知らない新しいものに決め直します（gkill のクイックインストールの直後と同じ状態です）。%n%n後で gkill の管理の画面に入るときは、gkill のフォルダで「gkill_server reset_password <管理者の利用者 ID>」を実行して決め直してください。%n%n続けますか？
en.AdminResetConfirm=The gkill administrator password will be reset to a new one that nobody knows (the same state as right after a Quick install of gkill).%n%nTo open the gkill administration pages later, run "gkill_server reset_password <administrator user ID>" in the gkill folder to set it again.%n%nContinue?
ja.AdminErrorPassword=管理者のパスワードを入れるか、「分からない」を選んでください。
en.AdminErrorPassword=Enter the administrator password, or choose "I do not know".
ja.AccountTitle=取り込み先の利用者
en.AccountTitle=User that receives the records
ja.AccountDescription=つなぐ gkill の利用者を入れてください。パスワードは sha256 にして保存します。入れ直さないときは空欄のままにしてください。パスワードが分からないときは、gkill のフォルダで「gkill_server reset_password <利用者 ID>」を実行して決め直してください。
en.AccountDescription=Enter the gkill user. The password is stored as a sha256 hash. Leave it blank to keep the saved one. If you do not know the password, run "gkill_server reset_password <user ID>" in the gkill folder to set it again.
ja.AccountUser=利用者 ID:
en.AccountUser=User ID:
ja.AccountPassword=パスワード:
en.AccountPassword=Password:
ja.AccountPrefix=端末別の利用者の接頭辞（例: myuser_auto_）:
en.AccountPrefix=Prefix of the per-device users (for example myuser_auto_):
ja.AccountAutoPassword=端末別の利用者の共通のパスワード:
en.AccountAutoPassword=Shared password of the per-device users:
ja.AccountErrorUser=利用者 ID（または接頭辞）を入れてください。
en.AccountErrorUser=Enter a user ID (or a prefix).
ja.AccountErrorPassword=パスワードを入れてください。
en.AccountErrorPassword=Enter a password.
ja.CollectTitle=集める記録
en.CollectTitle=What to collect
ja.CollectDescription=集める記録を選んでください。後から「設定を変える」で変えられます。
en.CollectDescription=Choose what to collect. You can change this later with "Change settings".
ja.CollectSession=端末の利用（ロック・解除・ログオン・電源。常に記録します）
en.CollectSession=Device use (lock, unlock, sign-in, power; always recorded)
ja.CollectApp=アプリの利用（操作したウィンドウ）
en.CollectApp=App use (windows you operated)
ja.CollectWifi=Wi-Fi（つないだネットワーク名。Windows の位置情報の許可が要ります）
en.CollectWifi=Wi-Fi (network names; requires Windows location permission)
ja.CollectBluetooth=Bluetooth（つないだ機器）
en.CollectBluetooth=Bluetooth (connected devices)
ja.CollectCharging=充電
en.CollectCharging=Charging
ja.CollectScreenshot=スクリーンショット
en.CollectScreenshot=Screenshots
ja.CollectBrowsing=Chrome の閲覧（拡張機能を入れたとき）
en.CollectBrowsing=Chrome browsing (with the extension)
ja.CollectPlayback=Chrome の動画の再生（拡張機能を入れたとき）
en.CollectPlayback=Chrome video playback (with the extension)
ja.SettingsTitle=収集の設定
en.SettingsTitle=Collection settings
ja.SettingsDescription=端末名は記録に刻まれるので、一度決めたら変えられません。
en.SettingsDescription=The device name is stamped on every record, so it cannot be changed once set.
ja.SettingsDevice=端末名（英数字。_ は使えません）:
en.SettingsDevice=Device name (letters and digits; no _):
ja.SettingsUsageTitle=端末の利用の記録のタイトル（空なら既定）:
en.SettingsUsageTitle=Title of the device-use records (blank for the default):
ja.SettingsInterval=スクリーンショットの間隔（例: 1h・30m）:
en.SettingsInterval=Screenshot interval (for example 1h, 30m):
ja.SettingsImportTime=毎日の取り込みの時刻（HH:MM）:
en.SettingsImportTime=Daily import time (HH:MM):
ja.SettingsPort=Chrome 拡張の受け口のポート:
en.SettingsPort=Port for the Chrome extension:
ja.SettingsErrorDevice=端末名を入れてください。
en.SettingsErrorDevice=Enter a device name.
ja.MaintTitle=gkill_autolog はインストール済みです
en.MaintTitle=gkill_autolog is already installed
ja.MaintDescription=入っている版: %1%nこのインストーラーの版: %2%n%n何をしますか？
en.MaintDescription=Installed version: %1%nThis installer: %2%n%nWhat do you want to do?
ja.MaintRepair=修復する（同じ版を入れ直す。設定と記録はそのまま）
en.MaintRepair=Repair (reinstall the same version; settings and records are kept)
ja.MaintUpdate=版 %1 へ更新する（設定と記録はそのまま）
en.MaintUpdate=Update to version %1 (settings and records are kept)
ja.MaintSettings=設定を変える（つなぐ gkill・取り込み先・集める記録・収集の設定）
en.MaintSettings=Change settings (gkill to connect to, where records go, what to collect, collection settings)
ja.MaintUninstall=アンインストールする
en.MaintUninstall=Uninstall
ja.DetectFailed=今の設定を読めませんでした。既定の値で画面を出します。
en.DetectFailed=Could not read the current settings. The pages show the default values.
ja.StopFailed=動いている gkill_autolog を止められませんでした。タスクトレイのアイコンから「収集を止める」を選んでから、もう一度実行してください。
en.StopFailed=Could not stop the running gkill_autolog. Choose "Stop collecting" from the notification area icon, then run the installer again.
ja.RunningSetup=gkill_autolog を設定しています（gkill とつなぐ・タスクを登録する）...
en.RunningSetup=Setting up gkill_autolog (connecting to gkill, registering tasks)...
ja.SetupFailed=gkill_autolog の設定に失敗しました。%n%n%1%nファイルは入っています。gkill を起動してから、このインストーラーをもう一度実行してください。
en.SetupFailed=Setting up gkill_autolog failed.%n%n%1%nThe files are installed. Start gkill, then run this installer again.
ja.FinishedText=gkill_autolog はタスクトレイ（画面の右下。隠れているときは ^ の中）に常駐して記録を集めます。アイコンを右クリックすると、状況・今すぐ取り込む・設定を変える・収集を止める、を選べます。
en.FinishedText=gkill_autolog runs in the notification area (bottom right; look inside ^ if hidden) and collects records. Right-click the icon to see the status, import now, change settings or stop collecting.
ja.FinishedChrome=Chrome の閲覧と再生を記録するには、拡張機能を読み込んでください:%n  1. Chrome で chrome://extensions を開き、右上の「デベロッパー モード」を入れる%n  2.「パッケージ化されていない拡張機能を読み込む」で、下の欄のフォルダを選ぶ%n設定は拡張機能が自動で読みます（トークンを貼る必要はありません）。
en.FinishedChrome=To record Chrome browsing and playback, load the extension:%n  1. Open chrome://extensions in Chrome and turn on "Developer mode" (top right)%n  2. Click "Load unpacked" and choose the folder shown below%nThe extension reads its settings automatically (no token to paste).
ja.FinishedLegacy=手で入れた gkill_autolog のタスクを、このインストールのものに置き換えました。同期スクリプトなどから作業ツリーの run_import.ps1 を呼んでいるなら、外すか、AUTOLOG_EXE をインストールした autolog.exe へ向けてください（2つの autolog が同じ記録を扱わないように）。
en.FinishedLegacy=The manually registered gkill_autolog tasks were replaced by this installation. If a sync script calls run_import.ps1 from a working tree, remove that call or point AUTOLOG_EXE to the installed autolog.exe (so that two autologs do not handle the same records).
ja.OpenExtFolder=Chrome 拡張機能のフォルダを開く
en.OpenExtFolder=Open the Chrome extension folder
ja.OpenChromeExtensions=Chrome の拡張機能の画面を開く
en.OpenChromeExtensions=Open the Chrome extensions page
ja.DeleteDataConfirm=記録データ（%1）も消しますか？%n%n「いいえ」なら残します。消すと元に戻せません。
en.DeleteDataConfirm=Also delete the collected records (%1)?%n%nChoose No to keep them. Deleting cannot be undone.
ja.UninstallChromeNote=Chrome の拡張機能は Chrome の拡張機能の画面から外してください。gkill に取り込んだ記録と、gkill の利用者には触りません。
en.UninstallChromeNote=Remove the Chrome extension from the Chrome extensions page. Records already imported into gkill and gkill users are not touched.

[Files]
Source: "{#BuildDir}\autolog.exe"; DestDir: "{app}"; Flags: ignoreversion
Source: "{#BuildDir}\autologw.exe"; DestDir: "{app}"; Flags: ignoreversion
Source: "{#BuildDir}\chrome_ext\*"; DestDir: "{app}\chrome_ext"; Flags: ignoreversion recursesubdirs
; トレイの「設定を変える」から起動するインストーラーの写し。写しから動いているときは自分自身を上書きしない
Source: "{srcexe}"; DestDir: "{app}"; DestName: "autolog_setup.exe"; Flags: external ignoreversion; Check: NotRunningFromInstalledCopy

[Registry]
; 親のキーも、ほかに何も無ければアンインストールで消す
Root: HKCU; Subkey: "Software\gkill_autolog"; Flags: uninsdeletekeyifempty
Root: HKCU; Subkey: "Software\gkill_autolog\installer"; ValueType: string; ValueName: "AutologHomeDir"; ValueData: "{code:GetAutologHomeDir}"; Flags: uninsdeletekey
; アンインストールで同じタスクを消すため（試験用の接頭辞で入れたものを、本番の接頭辞で消しに行かない）
Root: HKCU; Subkey: "Software\gkill_autolog\installer"; ValueType: string; ValueName: "TaskPrefix"; ValueData: "{code:GetTaskPrefix}"; Flags: uninsdeletekey

[Run]
Filename: "{app}\chrome_ext"; Description: "{cm:OpenExtFolder}"; Flags: postinstall shellexec nowait skipifsilent unchecked; Check: ChromeWanted
Filename: "chrome.exe"; Parameters: "chrome://extensions"; Description: "{cm:OpenChromeExtensions}"; Flags: postinstall shellexec nowait skipifsilent unchecked; Check: ChromePageWanted

[UninstallRun]
Filename: "{app}\autolog.exe"; Parameters: "autostart unregister{code:GetAutologArgs}"; WorkingDir: "{app}"; Flags: runhidden waituntilterminated; RunOnceId: "UnregisterAutostart"

[UninstallDelete]
Type: files; Name: "{app}\chrome_ext\installed_settings.json"

[Code]
const
  UninstallKey = 'Software\Microsoft\Windows\CurrentVersion\Uninstall\{#AppIdGuid}_is1';
  InstallerKey = 'Software\gkill_autolog\installer';
  // 保守ページの選択肢の並び
  MaintIndexRepair = 0;
  MaintIndexSettings = 1;
  MaintIndexUninstall = 2;

var
  MaintenancePage: TInputOptionWizardPage;
  TypePage: TInputOptionWizardPage;
  TargetPage: TInputOptionWizardPage;
  RemotePage: TInputQueryWizardPage;
  InsecureCheck: TNewCheckBox;
  DestPage: TInputOptionWizardPage;
  AdminPage: TInputQueryWizardPage;
  AdminResetCheck: TNewCheckBox;
  // 完了画面の拡張のフォルダ。長いパスは文の欄では折り返しで下の文を押し出すので、コピーできる欄に分けて出す
  ExtFolderEdit: TNewEdit;
  AccountPage: TInputQueryWizardPage;
  CollectPage: TInputOptionWizardPage;
  SettingsPage: TInputQueryWizardPage;
  IsMaintenance: Boolean;
  InstalledVersion: String;
  LaunchedUninstaller: Boolean;
  DetectLines: TArrayOfString;
  UninstallHomeDir: String;
  // setup apply へ渡す入力の行（WriteInputFile が組む）
  InputLines: TArrayOfString;
  // setup apply が失敗したか（ファイルは入ったが設定ができていない）
  SetupFailed: Boolean;

function TestParam(const Name: String): String;
begin
  Result := ExpandConstant('{param:' + Name + '|}');
end;

function GetTaskPrefix(Param: String): String;
begin
  Result := TestParam('TASKPREFIX');
end;

// autolog.exe へ渡す、試験用の引数（無ければ空）。本番のインストールでは何も付かない。
// アンインストーラーには入れたときの引数が渡らないので、入れたときにレジストリへ残した値を使う
// （[UninstallRun] はレジストリを消す前に走る）。
function GetAutologArgs(Param: String): String;
var
  Home: String;
  Prefix: String;
begin
  Result := '';
  if IsUninstaller() then
  begin
    if not RegQueryStringValue(HKCU, InstallerKey, 'AutologHomeDir', Home) then
      Home := '';
    if not RegQueryStringValue(HKCU, InstallerKey, 'TaskPrefix', Prefix) then
      Prefix := '';
  end
  else
  begin
    Home := TestParam('AUTOLOGHOME');
    Prefix := TestParam('TASKPREFIX');
  end;
  if Home <> '' then
    Result := Result + ' --home ' + AddQuotes(Home);
  if Prefix <> '' then
    Result := Result + ' --task_prefix ' + AddQuotes(Prefix);
end;

function GetAutologHomeDir(Param: String): String;
begin
  if TestParam('AUTOLOGHOME') <> '' then
    Result := TestParam('AUTOLOGHOME')
  else
    Result := ExpandConstant('{localappdata}') + '\gkill_autolog';
end;

function NotRunningFromInstalledCopy(): Boolean;
begin
  Result := CompareText(ExpandConstant('{srcexe}'), ExpandConstant('{app}\autolog_setup.exe')) <> 0;
end;

// detect の出力（key=value の行）から値を引く。無ければ空
function Detected(const Key: String): String;
var
  I: Integer;
begin
  Result := '';
  for I := 0 to GetArrayLength(DetectLines) - 1 do
    if Pos(Key + '=', DetectLines[I]) = 1 then
    begin
      Result := Copy(DetectLines[I], Length(Key) + 2, Length(DetectLines[I]));
      exit;
    end;
end;

function DetectedTrue(const Key: String): Boolean;
begin
  Result := Detected(Key) = 'true';
end;

// これから入れる版の autolog.exe を {tmp} に出し、setup detect で画面の初期値をもらう（判定は detect が持つ）
procedure RunDetect();
var
  Output: TExecOutput;
  ResultCode: Integer;
  I: Integer;
begin
  SetArrayLength(DetectLines, 0);
  try
    ExtractTemporaryFile('autolog.exe');
  except
    Log('autolog.exe を取り出せません: ' + GetExceptionMessage);
    exit;
  end;
  if (not ExecAndCaptureOutput(ExpandConstant('{tmp}\autolog.exe'), 'setup detect' + GetAutologArgs(''),
      ExpandConstant('{tmp}'), SW_HIDE, ewWaitUntilTerminated, ResultCode, Output)) or (ResultCode <> 0) then
  begin
    Log('setup detect に失敗しました');
    for I := 0 to GetArrayLength(Output.StdErr) - 1 do
      Log(Output.StdErr[I]);
    if not WizardSilent() then
      MsgBox(CustomMessage('DetectFailed'), mbInformation, MB_OK);
    exit;
  end;
  DetectLines := Output.StdOut;
  for I := 0 to GetArrayLength(DetectLines) - 1 do
    Log(DetectLines[I]);
end;

function InitializeSetup(): Boolean;
begin
  IsMaintenance := RegQueryStringValue(HKCU, UninstallKey, 'DisplayVersion', InstalledVersion);
  Result := True;
end;

procedure InitializeWizard();
var
  After: Integer;
begin
  After := wpWelcome;
  if IsMaintenance then
  begin
    MaintenancePage := CreateInputOptionPage(wpWelcome, CustomMessage('MaintTitle'),
      FmtMessage(CustomMessage('MaintDescription'), [InstalledVersion, '{#AppVersion}']), '', True, False);
    if InstalledVersion = '{#AppVersion}' then
      MaintenancePage.Add(CustomMessage('MaintRepair'))
    else
      MaintenancePage.Add(FmtMessage(CustomMessage('MaintUpdate'), ['{#AppVersion}']));
    MaintenancePage.Add(CustomMessage('MaintSettings'));
    MaintenancePage.Add(CustomMessage('MaintUninstall'));
    MaintenancePage.SelectedValueIndex := MaintIndexRepair;
    After := MaintenancePage.ID;
  end;

  ExtFolderEdit := TNewEdit.Create(WizardForm);
  ExtFolderEdit.Parent := WizardForm.FinishedPage;
  ExtFolderEdit.ReadOnly := True;
  ExtFolderEdit.Left := WizardForm.FinishedLabel.Left;
  ExtFolderEdit.Width := WizardForm.FinishedLabel.Width;
  ExtFolderEdit.Visible := False;

  TypePage := CreateInputOptionPage(After, CustomMessage('TypeTitle'), CustomMessage('TypeDescription'), '', True, False);
  TypePage.Add(CustomMessage('TypeQuick'));
  TypePage.Add(CustomMessage('TypeCustom'));

  TargetPage := CreateInputOptionPage(TypePage.ID, CustomMessage('TargetTitle'), CustomMessage('TargetDescription'), '', True, False);
  TargetPage.Add(CustomMessage('TargetSamePC'));
  TargetPage.Add(CustomMessage('TargetRemote'));

  RemotePage := CreateInputQueryPage(TargetPage.ID, CustomMessage('RemoteTitle'), CustomMessage('RemoteDescription'), '');
  RemotePage.Add(CustomMessage('RemoteURL'), False);
  InsecureCheck := TNewCheckBox.Create(RemotePage);
  InsecureCheck.Parent := RemotePage.Surface;
  InsecureCheck.Top := RemotePage.Edits[0].Top + RemotePage.Edits[0].Height + ScaleY(10);
  InsecureCheck.Width := RemotePage.SurfaceWidth;
  InsecureCheck.Caption := CustomMessage('RemoteInsecure');

  DestPage := CreateInputOptionPage(RemotePage.ID, CustomMessage('DestTitle'), CustomMessage('DestDescription'), '', True, False);
  DestPage.Add(CustomMessage('DestAuto'));
  DestPage.Add(CustomMessage('DestExisting'));

  AdminPage := CreateInputQueryPage(DestPage.ID, CustomMessage('AdminTitle'), CustomMessage('AdminDescription'), '');
  AdminPage.Add(CustomMessage('AdminUser'), False);
  AdminPage.Add(CustomMessage('AdminPassword'), True);
  AdminPage.Add(CustomMessage('AdminMainUser'), False);
  AdminResetCheck := TNewCheckBox.Create(AdminPage);
  AdminResetCheck.Parent := AdminPage.Surface;
  AdminResetCheck.Top := AdminPage.Edits[2].Top + AdminPage.Edits[2].Height + ScaleY(12);
  AdminResetCheck.Width := AdminPage.SurfaceWidth;
  AdminResetCheck.Height := ScaleY(34);
  AdminResetCheck.Caption := CustomMessage('AdminReset');

  AccountPage := CreateInputQueryPage(AdminPage.ID, CustomMessage('AccountTitle'), CustomMessage('AccountDescription'), '');
  AccountPage.Add(CustomMessage('AccountUser'), False);
  AccountPage.Add(CustomMessage('AccountPassword'), True);

  CollectPage := CreateInputOptionPage(AccountPage.ID, CustomMessage('CollectTitle'), CustomMessage('CollectDescription'), '', False, False);
  CollectPage.Add(CustomMessage('CollectSession'));
  CollectPage.Add(CustomMessage('CollectApp'));
  CollectPage.Add(CustomMessage('CollectWifi'));
  CollectPage.Add(CustomMessage('CollectBluetooth'));
  CollectPage.Add(CustomMessage('CollectCharging'));
  CollectPage.Add(CustomMessage('CollectScreenshot'));
  CollectPage.Add(CustomMessage('CollectBrowsing'));
  CollectPage.Add(CustomMessage('CollectPlayback'));
  // 「端末の利用」は外せない（collector_start / collector_stop が他の記録の区間を閉じる土台）
  CollectPage.CheckListBox.ItemEnabled[0] := False;

  SettingsPage := CreateInputQueryPage(CollectPage.ID, CustomMessage('SettingsTitle'), CustomMessage('SettingsDescription'), '');
  SettingsPage.Add(CustomMessage('SettingsDevice'), False);
  SettingsPage.Add(CustomMessage('SettingsUsageTitle'), False);
  SettingsPage.Add(CustomMessage('SettingsInterval'), False);
  SettingsPage.Add(CustomMessage('SettingsImportTime'), False);
  SettingsPage.Add(CustomMessage('SettingsPort'), False);

  // 画面の初期値は detect がまとめて出す（今の設定・手で入れた環境・同じ PC の gkill から）
  RunDetect();
  if DetectedTrue('local_gkill') then
    TypePage.SelectedValueIndex := 0
  else
    TypePage.SelectedValueIndex := 1;
  if Detected('initial.target') = 'remote' then
    TargetPage.SelectedValueIndex := 1
  else
    TargetPage.SelectedValueIndex := 0;
  RemotePage.Values[0] := Detected('initial.base_url');
  InsecureCheck.Checked := DetectedTrue('initial.insecure');
  if Detected('initial.dest') = 'existing_user' then
    DestPage.SelectedValueIndex := 1
  else
    DestPage.SelectedValueIndex := 0;
  AdminPage.Values[0] := Detected('initial.admin_user');
  AdminPage.Values[2] := Detected('initial.main_user');
  if not DetectedTrue('initial.admin_needed') then
    // 説明の欄は2行まで。2つの文をつなぐと切れるので、空欄でよいことを伝える文だけにする
    AdminPage.Description := CustomMessage('AdminDescriptionOptional');
  CollectPage.Values[0] := True;
  CollectPage.Values[1] := Detected('initial.collect_app') <> 'off';
  CollectPage.Values[2] := Detected('initial.collect_wifi') <> 'off';
  CollectPage.Values[3] := Detected('initial.collect_bluetooth') <> 'off';
  CollectPage.Values[4] := Detected('initial.collect_charging') <> 'off';
  CollectPage.Values[5] := Detected('initial.collect_screenshot') <> 'off';
  CollectPage.Values[6] := Detected('initial.collect_browsing') <> 'off';
  CollectPage.Values[7] := Detected('initial.collect_playback') <> 'off';
  SettingsPage.Values[0] := Detected('initial.device');
  SettingsPage.Values[1] := Detected('initial.usage_title');
  SettingsPage.Values[2] := Detected('initial.screenshot_interval');
  SettingsPage.Values[3] := Detected('initial.import_time');
  SettingsPage.Values[4] := Detected('initial.ingest_port');
  // 一度決めた端末名は変えさせない（記録が別の端末として分かれる）
  SettingsPage.Edits[0].Enabled := not DetectedTrue('initial.device_locked');
end;

function Unattended(): Boolean;
begin
  Result := TestParam('INPUTFILE') <> '';
end;

function IsQuick(): Boolean;
begin
  Result := (not IsMaintenance) and (TypePage.SelectedValueIndex = 0);
end;

// 設定の画面（つなぐ先〜収集の設定）を出すか。初回のカスタムと、保守の「設定を変える」
function ShowSettingsPages(): Boolean;
begin
  if Unattended() then
    Result := False
  else if IsMaintenance then
    Result := MaintenancePage.SelectedValueIndex = MaintIndexSettings
  else
    Result := TypePage.SelectedValueIndex = 1;
end;

function SamePC(): Boolean;
begin
  if ShowSettingsPages() then
    Result := TargetPage.SelectedValueIndex = 0
  else if IsQuick() then
    Result := True
  else
    Result := Detected('initial.target') <> 'remote';
end;

// 取り込み先が端末別の専用利用者か（既定）
function AutoUsers(): Boolean;
begin
  if ShowSettingsPages() then
    Result := DestPage.SelectedValueIndex = 0
  else if IsQuick() then
    Result := True
  else
    Result := Detected('initial.dest') <> 'existing_user';
end;

// 管理者の画面を出すか。同じ PC の端末別の専用利用者で、設定の画面を出すときと、クイックでまだ整えていないとき
function ShowAdminPage(): Boolean;
begin
  Result := (not Unattended()) and SamePC() and AutoUsers() and
    (ShowSettingsPages() or (IsQuick() and DetectedTrue('initial.admin_needed')));
end;

// 利用者 ID とパスワード（または接頭辞と共通のパスワード）の画面を出すか。同じ PC の端末別の専用利用者では出さない
function ShowAccountPage(): Boolean;
begin
  Result := ShowSettingsPages() and not (SamePC() and AutoUsers());
end;

function ChromeWanted(): Boolean;
begin
  if ShowSettingsPages() then
    Result := CollectPage.Values[6] or CollectPage.Values[7]
  else
    Result := (Detected('initial.collect_browsing') <> 'off') or (Detected('initial.collect_playback') <> 'off');
end;

// Chrome が入っているか。chrome.exe は App Paths の登録で見つかるので、同じ所を見る
// （無い PC で「拡張機能の画面を開く」を選ぶと、ShellExecuteEx の誤りの箱が出て完了画面が閉じられなくなる）
function ChromeInstalled(): Boolean;
var
  Key: String;
begin
  Key := 'SOFTWARE\Microsoft\Windows\CurrentVersion\App Paths\chrome.exe';
  Result := RegKeyExists(HKCU, Key) or RegKeyExists(HKLM, Key);
  if (not Result) and IsWin64 then
    Result := RegKeyExists(HKLM64, Key) or RegKeyExists(HKLM32, Key);
end;

function ChromePageWanted(): Boolean;
begin
  Result := ChromeWanted() and ChromeInstalled();
end;

function ShouldSkipPage(PageID: Integer): Boolean;
begin
  Result := False;
  if PageID = TypePage.ID then
    Result := IsMaintenance or Unattended()
  else if (PageID = TargetPage.ID) or (PageID = DestPage.ID) or (PageID = CollectPage.ID) or (PageID = SettingsPage.ID) then
    Result := not ShowSettingsPages()
  else if PageID = RemotePage.ID then
    Result := (not ShowSettingsPages()) or SamePC()
  else if PageID = AdminPage.ID then
    Result := not ShowAdminPage()
  else if PageID = AccountPage.ID then
    Result := not ShowAccountPage();
end;

procedure CurPageChanged(CurPageID: Integer);
begin
  if CurPageID = AccountPage.ID then
  begin
    // 取り込み先で欄の意味が変わる（今ある利用者: ID とパスワード / 端末別: 接頭辞と共通のパスワード）
    if AutoUsers() then
    begin
      AccountPage.PromptLabels[0].Caption := CustomMessage('AccountPrefix');
      AccountPage.PromptLabels[1].Caption := CustomMessage('AccountAutoPassword');
      if AccountPage.Values[0] = '' then
        AccountPage.Values[0] := Detected('initial.auto_prefix');
    end
    else
    begin
      AccountPage.PromptLabels[0].Caption := CustomMessage('AccountUser');
      AccountPage.PromptLabels[1].Caption := CustomMessage('AccountPassword');
      if AccountPage.Values[0] = '' then
        AccountPage.Values[0] := Detected('initial.user');
    end;
  end
  else if CurPageID = wpFinished then
  begin
    WizardForm.FinishedLabel.Caption := CustomMessage('FinishedText');
    if ChromeWanted() then
      WizardForm.FinishedLabel.Caption := WizardForm.FinishedLabel.Caption + #13#10#13#10 + CustomMessage('FinishedChrome');
    if Detected('legacy_tasks') <> '' then
      WizardForm.FinishedLabel.Caption := WizardForm.FinishedLabel.Caption + #13#10#13#10 + CustomMessage('FinishedLegacy');
    // 文の欄の高さは、Inno が最初の文に合わせて決めたまま。足した文が切れないように高さを合わせ直し、
    // 下の「開く」のチェックボックスをその下へずらす
    WizardForm.AdjustLabelHeight(WizardForm.FinishedLabel);
    WizardForm.RunList.Top := WizardForm.FinishedLabel.Top + WizardForm.FinishedLabel.Height + ScaleY(12);
    if ChromeWanted() then
    begin
      ExtFolderEdit.Text := ExpandConstant('{app}\chrome_ext');
      ExtFolderEdit.Top := WizardForm.FinishedLabel.Top + WizardForm.FinishedLabel.Height + ScaleY(8);
      ExtFolderEdit.Visible := True;
      WizardForm.RunList.Top := ExtFolderEdit.Top + ExtFolderEdit.Height + ScaleY(12);
    end;
  end;
end;

// 入力欄の確認だけ（形の検査そのものは autolog setup apply が行う）
function NextButtonClick(CurPageID: Integer): Boolean;
var
  UninstallString: String;
  ResultCode: Integer;
  HasPassword: Boolean;
begin
  Result := True;
  if IsMaintenance and (CurPageID = MaintenancePage.ID) and (MaintenancePage.SelectedValueIndex = MaintIndexUninstall) then
  begin
    if RegQueryStringValue(HKCU, UninstallKey, 'UninstallString', UninstallString) then
      ShellExec('', RemoveQuotes(UninstallString), '', '', SW_SHOWNORMAL, ewNoWait, ResultCode);
    LaunchedUninstaller := True;
    WizardForm.Close;
    Result := False;
  end
  else if ((CurPageID = TypePage.ID) and IsQuick()) or ((CurPageID = TargetPage.ID) and SamePC()) then
  begin
    if not DetectedTrue('local_gkill') then
    begin
      SuppressibleMsgBox(CustomMessage('NoLocalGkill'), mbError, MB_OK, IDOK);
      Result := False;
    end;
  end
  else if (CurPageID = RemotePage.ID) and (Trim(RemotePage.Values[0]) = '') then
  begin
    SuppressibleMsgBox(CustomMessage('RemoteErrorURL'), mbError, MB_OK, IDOK);
    Result := False;
  end
  else if CurPageID = AdminPage.ID then
  begin
    if AdminResetCheck.Checked then
      Result := SuppressibleMsgBox(CustomMessage('AdminResetConfirm'), mbConfirmation, MB_YESNO, IDYES) = IDYES
    else if (AdminPage.Values[1] = '') and DetectedTrue('initial.admin_needed') then
    begin
      SuppressibleMsgBox(CustomMessage('AdminErrorPassword'), mbError, MB_OK, IDOK);
      Result := False;
    end;
  end
  else if CurPageID = AccountPage.ID then
  begin
    // 保存済みのパスワードを使い続けられるのは、同じ利用者（同じ接頭辞）のままのときだけ
    if AutoUsers() then
      HasPassword := DetectedTrue('initial.has_auto_password') and (Trim(AccountPage.Values[0]) = Detected('initial.auto_prefix'))
    else
      HasPassword := DetectedTrue('initial.has_password') and (Trim(AccountPage.Values[0]) = Detected('initial.user'));
    if Trim(AccountPage.Values[0]) = '' then
    begin
      SuppressibleMsgBox(CustomMessage('AccountErrorUser'), mbError, MB_OK, IDOK);
      Result := False;
    end
    else if (AccountPage.Values[1] = '') and (not HasPassword) then
    begin
      SuppressibleMsgBox(CustomMessage('AccountErrorPassword'), mbError, MB_OK, IDOK);
      Result := False;
    end;
  end
  else if (CurPageID = SettingsPage.ID) and (Trim(SettingsPage.Values[0]) = '') then
  begin
    SuppressibleMsgBox(CustomMessage('SettingsErrorDevice'), mbError, MB_OK, IDOK);
    Result := False;
  end;
end;

procedure CancelButtonClick(CurPageID: Integer; var Cancel, Confirm: Boolean);
begin
  if LaunchedUninstaller then
    Confirm := False;
end;

// ファイルを写す前に、動いている常駐を止める（動いたままだと exe を上書きできない）
function PrepareToInstall(var NeedsRestart: Boolean): String;
var
  ResultCode: Integer;
begin
  Result := '';
  if FileExists(ExpandConstant('{app}\autolog.exe')) then
  begin
    if (not Exec(ExpandConstant('{app}\autolog.exe'), 'autostart stop' + GetAutologArgs(''), ExpandConstant('{app}'),
        SW_HIDE, ewWaitUntilTerminated, ResultCode)) or (ResultCode <> 0) then
      Result := CustomMessage('StopFailed');
  end;
end;

function OnOff(Value: Boolean): String;
begin
  if Value then
    Result := 'on'
  else
    Result := 'off';
end;

function BoolText(Value: Boolean): String;
begin
  if Value then
    Result := 'true'
  else
    Result := 'false';
end;

// 画面で決めたことを setup apply の入力（key=value）にする。パスワードはコマンドラインに載せない（プロセスの一覧から見える）
procedure AddLine(const Key: String; const Value: String);
var
  N: Integer;
begin
  N := GetArrayLength(InputLines);
  SetArrayLength(InputLines, N + 1);
  InputLines[N] := Key + '=' + Value;
end;

function WriteInputFile(): String;
begin
  SetArrayLength(InputLines, 0);
  if SamePC() then
    AddLine('target', 'same_pc')
  else
    AddLine('target', 'remote');
  if AutoUsers() then
    AddLine('dest', 'auto_users')
  else
    AddLine('dest', 'existing_user');

  if ShowAdminPage() then
  begin
    // 管理者のパスワードは setup apply がこの1回だけ使い、保存しない
    AddLine('admin_user', Trim(AdminPage.Values[0]));
    AddLine('admin_password', AdminPage.Values[1]);
    AddLine('admin_reset', BoolText(AdminResetCheck.Checked));
    AddLine('main_user', Trim(AdminPage.Values[2]));
  end
  else
    AddLine('main_user', Detected('initial.main_user'));

  if ShowAccountPage() and (not AutoUsers()) then
  begin
    AddLine('user', Trim(AccountPage.Values[0]));
    AddLine('password', AccountPage.Values[1]);
  end
  else
    AddLine('user', Detected('initial.user'));

  if SamePC() then
  begin
    // 同じ PC の gkill の待ち受けは detect が探した（空なら apply が探し直す）
    AddLine('base_url', Detected('local_gkill_base_url'));
    AddLine('insecure', Detected('local_gkill_insecure'));
    AddLine('auto_prefix', Detected('initial.auto_prefix'));
  end
  else if ShowSettingsPages() then
  begin
    AddLine('base_url', Trim(RemotePage.Values[0]));
    AddLine('insecure', BoolText(InsecureCheck.Checked));
    if AutoUsers() then
    begin
      AddLine('auto_prefix', Trim(AccountPage.Values[0]));
      AddLine('auto_password', AccountPage.Values[1]);
    end;
  end
  else
  begin
    AddLine('base_url', Detected('initial.base_url'));
    AddLine('insecure', Detected('initial.insecure'));
    AddLine('auto_prefix', Detected('initial.auto_prefix'));
  end;

  if ShowSettingsPages() then
  begin
    AddLine('device', Trim(SettingsPage.Values[0]));
    AddLine('usage_title', Trim(SettingsPage.Values[1]));
    AddLine('screenshot_interval', Trim(SettingsPage.Values[2]));
    AddLine('import_time', Trim(SettingsPage.Values[3]));
    AddLine('ingest_port', Trim(SettingsPage.Values[4]));
    AddLine('collect_app', OnOff(CollectPage.Values[1]));
    AddLine('collect_wifi', OnOff(CollectPage.Values[2]));
    AddLine('collect_bluetooth', OnOff(CollectPage.Values[3]));
    AddLine('collect_charging', OnOff(CollectPage.Values[4]));
    AddLine('collect_screenshot', OnOff(CollectPage.Values[5]));
    AddLine('collect_browsing', OnOff(CollectPage.Values[6]));
    AddLine('collect_playback', OnOff(CollectPage.Values[7]));
  end
  else
  begin
    // クイックと修復は detect の値のまま（クイックの初回は全部 on）
    AddLine('device', Detected('initial.device'));
    AddLine('usage_title', Detected('initial.usage_title'));
    AddLine('screenshot_interval', Detected('initial.screenshot_interval'));
    AddLine('import_time', Detected('initial.import_time'));
    AddLine('ingest_port', Detected('initial.ingest_port'));
    AddLine('collect_app', Detected('initial.collect_app'));
    AddLine('collect_wifi', Detected('initial.collect_wifi'));
    AddLine('collect_bluetooth', Detected('initial.collect_bluetooth'));
    AddLine('collect_charging', Detected('initial.collect_charging'));
    AddLine('collect_screenshot', Detected('initial.collect_screenshot'));
    AddLine('collect_browsing', Detected('initial.collect_browsing'));
    AddLine('collect_playback', Detected('initial.collect_playback'));
  end;

  AddLine('chrome_ext_dir', ExpandConstant('{app}\chrome_ext'));
  if TestParam('TASKPREFIX') <> '' then
    AddLine('task_prefix', TestParam('TASKPREFIX'));
  if TestParam('GKILLSERVER') <> '' then
    AddLine('gkill_server', TestParam('GKILLSERVER'));
  if TestParam('GKILLHOME') <> '' then
    AddLine('gkill_home', TestParam('GKILLHOME'));

  Result := ExpandConstant('{tmp}\autolog_setup_input.txt');
  SaveStringsToUTF8File(Result, InputLines, False);
end;

procedure RunAutologSetup();
var
  Output: TExecOutput;
  ResultCode: Integer;
  I: Integer;
  Text: String;
  InputFile: String;
begin
  WizardForm.StatusLabel.Caption := CustomMessage('RunningSetup');
  if Unattended() then
    InputFile := TestParam('INPUTFILE')
  else
    InputFile := WriteInputFile();
  if not ExecAndCaptureOutput(ExpandConstant('{app}\autolog.exe'), 'setup apply --input ' + AddQuotes(InputFile) + GetAutologArgs(''),
      ExpandConstant('{app}'), SW_HIDE, ewWaitUntilTerminated, ResultCode, Output) then
    ResultCode := -1;
  for I := 0 to GetArrayLength(Output.StdOut) - 1 do
    Log(Output.StdOut[I]);
  for I := 0 to GetArrayLength(Output.StdErr) - 1 do
    Log(Output.StdErr[I]);
  if ResultCode <> 0 then
  begin
    Text := '';
    for I := 0 to GetArrayLength(Output.StdErr) - 1 do
      Text := Text + Output.StdErr[I] + #13#10;
    SuppressibleMsgBox(FmtMessage(CustomMessage('SetupFailed'), [Text]), mbError, MB_OK, IDOK);
    SetupFailed := True;
  end;
end;

procedure CurStepChanged(CurStep: TSetupStep);
begin
  if CurStep = ssPostInstall then
    RunAutologSetup();
end;

// 設定に失敗したら 0 以外で終わる（無人のインストールが失敗に気づけるように。1〜8 は Inno 自身が使う）
function GetCustomSetupExitCode(): Integer;
begin
  if SetupFailed then
    Result := 10
  else
    Result := 0;
end;

// 記録データを消すかは利用者に聞く（既定は残す。無人のアンインストールでも残す）
procedure CurUninstallStepChanged(CurUninstallStep: TUninstallStep);
begin
  if CurUninstallStep = usUninstall then
  begin
    if not RegQueryStringValue(HKCU, InstallerKey, 'AutologHomeDir', UninstallHomeDir) then
      UninstallHomeDir := '';
  end
  else if CurUninstallStep = usPostUninstall then
  begin
    if (UninstallHomeDir <> '') and DirExists(UninstallHomeDir) then
    begin
      if SuppressibleMsgBox(FmtMessage(CustomMessage('DeleteDataConfirm'), [UninstallHomeDir]),
          mbConfirmation, MB_YESNO or MB_DEFBUTTON2, IDNO) = IDYES then
        DelTree(UninstallHomeDir, True, True, True);
    end;
    SuppressibleMsgBox(CustomMessage('UninstallChromeNote'), mbInformation, MB_OK, IDOK);
  end;
end;
