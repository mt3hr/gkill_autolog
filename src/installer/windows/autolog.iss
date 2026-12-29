; gkill_autolog の Windows インストーラー（Inno Setup 6）。
;
; このスクリプトが持つのは画面と、autolog.exe のサブコマンドの呼び出しだけ。何をどの順でするか
; （同じ PC の gkill とつなぐ・確かめる・止める・設定を書く・タスクを登録する・起動する）は
; すべて `autolog setup` / `autolog autostart`（src/autolog/internal/setup・internal/autostart）にあり、テストで固めてある。
; ここに分岐や処理が増えていたら、gkill の ADR-1004 と同じ分け方になっていない（src/tools/__tests__/windows_installer.test.mjs が検査する）。
;
; 呼ぶのは次の4つだけ:
;   ファイルのコピー前  autolog.exe autostart stop
;   画面を出す前        autolog.exe setup detect（これから入れるバージョンを {tmp} に出して呼ぶ）
;   ファイルのコピー後  autolog.exe setup apply --input <ファイル>（パスワードをコマンドラインに載せない）
;
; 言語は gkill と同じ7言語（[Languages] の名前がそのまま autolog の言語コード）。選んだ言語は入力のファイルの
; language で setup apply へ渡し、setup apply は config.env に AUTOLOG_LANGUAGE が無いときだけ書く
; （入れ直し・修復で利用者が選んだ言語を戻さない）。トレイ・エラー・記録の値の言語はその設定で決まる。
;   アンインストール    autolog.exe autostart unregister
;
; ビルドは `npm run build_windows_installer`（src/tools/build_windows_installer.mjs）。手動で ISCC を呼ぶときは
;   ISCC.exe /DAppVersion=<バージョン> /DBuildDir=<build/installer の絶対パス> src\installer\windows\autolog.iss
;
; 試験用の隠し引数（この PC の本番と衝突させずに試すため。利用者向けの画面には出さない）:
;   /AUTOLOGHOME=<記録の保存先>  /TASKPREFIX=<タスク名のプレフィックス>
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
; 言語の選択のデフォルトは Windows の表示言語（完全一致が無ければ主言語で合わせる。zh-TW なら zh）。7言語のどれにも
; 当たらないときは [Languages] の先頭が選ばれるので、先頭は英語にしておく（autolog が OS の言語を決めるルールと同じ）
LanguageDetectionMethod=uilanguage

[Languages]
Name: "en"; MessagesFile: "compiler:Default.isl"
Name: "ja"; MessagesFile: "compiler:Languages\Japanese.isl"
; 中国語（簡体）は Inno Setup に同梱されていないので、元リポジトリの非公式訳を languages/ に置いている（取得元はそのファイルの先頭）
Name: "zh"; MessagesFile: "languages\ChineseSimplified.isl"
Name: "ko"; MessagesFile: "compiler:Languages\Korean.isl"
Name: "es"; MessagesFile: "compiler:Languages\Spanish.isl"
Name: "fr"; MessagesFile: "compiler:Languages\French.isl"
Name: "de"; MessagesFile: "compiler:Languages\German.isl"

[CustomMessages]
ja.TypeTitle=インストールの種類
en.TypeTitle=Installation type
zh.TypeTitle=安装类型
ko.TypeTitle=설치 유형
es.TypeTitle=Tipo de instalación
fr.TypeTitle=Type d'installation
de.TypeTitle=Installationsart
ja.TypeDescription=インストール方法を選んでください。
en.TypeDescription=Choose how to install.
zh.TypeDescription=请选择安装方式。
ko.TypeDescription=설치 방법을 선택하세요.
es.TypeDescription=Elige cómo instalar.
fr.TypeDescription=Choisissez le mode d'installation.
de.TypeDescription=Wählen Sie, wie installiert werden soll.
ja.TypeQuick=クイック（おすすめ。この PC の gkill に端末別の利用者を作って取り込み、ふだんの利用者から見えるようにする。すべての種類の記録を集める）
en.TypeQuick=Quick (recommended: create a per-device user in gkill on this PC, import into it and make it visible from your usual user; collect everything)
zh.TypeQuick=快速（推荐。在本机的 gkill 中创建设备专用用户并导入，使平常使用的用户也能看到。收集所有记录）
ko.TypeQuick=빠른 설치(권장. 이 PC의 gkill에 기기별 사용자를 만들어 기록을 가져오고, 평소 사용자에게서 보이게 합니다. 모든 기록을 수집)
es.TypeQuick=Rápida (recomendada: crea un usuario por dispositivo en el gkill de este PC, importa en él y lo hace visible desde tu usuario habitual; recopila todo)
fr.TypeQuick=Rapide (recommandé : crée un utilisateur par appareil dans le gkill de ce PC, y importe les enregistrements et les rend visibles depuis votre utilisateur habituel ; collecte tout)
de.TypeQuick=Schnell (empfohlen: einen gerätespezifischen Benutzer in gkill auf diesem PC anlegen, in ihn importieren und für Ihren üblichen Benutzer sichtbar machen; alles erfassen)
ja.TypeCustom=カスタム（接続先の gkill・取り込み先・集める対象を決める）
en.TypeCustom=Custom (choose the gkill to connect to, where records go, and what to collect)
zh.TypeCustom=自定义（选择要连接的 gkill、导入目标和收集对象）
ko.TypeCustom=사용자 지정(연결할 gkill, 가져올 곳, 수집 대상을 정함)
es.TypeCustom=Personalizada (elige el gkill al que conectarse, a dónde van los registros y qué recopilar)
fr.TypeCustom=Personnalisée (choisissez le gkill auquel se connecter, la destination des enregistrements et ce qu'il faut collecter)
de.TypeCustom=Benutzerdefiniert (zu verbindendes gkill, Importziel und zu erfassende Daten festlegen)
ja.NoLocalGkill=この PC に gkill が見つかりません。先に gkill をインストールするか、「カスタム」で別の PC の gkill を選んでください。
en.NoLocalGkill=gkill was not found on this PC. Install gkill first, or choose "Custom" and connect to gkill on another PC.
zh.NoLocalGkill=在本机上找不到 gkill。请先安装 gkill，或选择“自定义”并连接其他电脑上的 gkill。
ko.NoLocalGkill=이 PC에서 gkill을 찾을 수 없습니다. 먼저 gkill을 설치하거나, '사용자 지정'에서 다른 PC의 gkill을 선택하세요.
es.NoLocalGkill=No se encontró gkill en este PC. Instala gkill primero o elige "Personalizada" y conéctate al gkill de otro PC.
fr.NoLocalGkill=gkill est introuvable sur ce PC. Installez d'abord gkill, ou choisissez « Personnalisée » pour vous connecter au gkill d'un autre PC.
de.NoLocalGkill=gkill wurde auf diesem PC nicht gefunden. Installieren Sie zuerst gkill oder wählen Sie „Benutzerdefiniert“ und verbinden Sie sich mit gkill auf einem anderen PC.
ja.TargetTitle=接続先の gkill
en.TargetTitle=gkill to connect to
zh.TargetTitle=要连接的 gkill
ko.TargetTitle=연결할 gkill
es.TargetTitle=gkill al que conectarse
fr.TargetTitle=gkill auquel se connecter
de.TargetTitle=Zu verbindendes gkill
ja.TargetDescription=記録を取り込む gkill を選んでください。
en.TargetDescription=Choose the gkill that receives the records.
zh.TargetDescription=请选择接收记录的 gkill。
ko.TargetDescription=기록을 가져올 gkill을 선택하세요.
es.TargetDescription=Elige el gkill que recibe los registros.
fr.TargetDescription=Choisissez le gkill qui reçoit les enregistrements.
de.TargetDescription=Wählen Sie das gkill, das die Aufzeichnungen empfängt.
ja.TargetSamePC=この PC の gkill
en.TargetSamePC=gkill on this PC
zh.TargetSamePC=本机的 gkill
ko.TargetSamePC=이 PC의 gkill
es.TargetSamePC=gkill de este PC
fr.TargetSamePC=Le gkill de ce PC
de.TargetSamePC=gkill auf diesem PC
ja.TargetRemote=別の PC の gkill（URL とパスワードを入力する）
en.TargetRemote=gkill on another PC (enter its URL and a password)
zh.TargetRemote=其他电脑上的 gkill（输入 URL 和密码）
ko.TargetRemote=다른 PC의 gkill(URL과 비밀번호 입력)
es.TargetRemote=gkill de otro PC (introduce su URL y una contraseña)
fr.TargetRemote=Le gkill d'un autre PC (saisissez son URL et un mot de passe)
de.TargetRemote=gkill auf einem anderen PC (URL und Passwort eingeben)
ja.RemoteTitle=別の PC の gkill
en.RemoteTitle=gkill on another PC
zh.RemoteTitle=其他电脑上的 gkill
ko.RemoteTitle=다른 PC의 gkill
es.RemoteTitle=gkill de otro PC
fr.RemoteTitle=gkill d'un autre PC
de.RemoteTitle=gkill auf einem anderen PC
ja.RemoteDescription=接続先の gkill の URL を入力してください。
en.RemoteDescription=Enter the URL of the gkill to connect to.
zh.RemoteDescription=请输入要连接的 gkill 的 URL。
ko.RemoteDescription=연결할 gkill의 URL을 입력하세요.
es.RemoteDescription=Introduce la URL del gkill al que conectarse.
fr.RemoteDescription=Saisissez l'URL du gkill auquel se connecter.
de.RemoteDescription=Geben Sie die URL des zu verbindenden gkill ein.
ja.RemoteURL=URL（例: https://192.0.2.10:9999）:
en.RemoteURL=URL (for example https://192.0.2.10:9999):
zh.RemoteURL=URL（例: https://192.0.2.10:9999）:
ko.RemoteURL=URL(예: https://192.0.2.10:9999):
es.RemoteURL=URL (por ejemplo https://192.0.2.10:9999):
fr.RemoteURL=URL (par exemple https://192.0.2.10:9999) :
de.RemoteURL=URL (z. B. https://192.0.2.10:9999):
ja.RemoteInsecure=自己署名の証明書を許可する（gkill を自己署名の HTTPS で動かしているとき）
en.RemoteInsecure=Allow a self-signed certificate (when gkill runs on HTTPS with a self-signed certificate)
zh.RemoteInsecure=允许自签名证书（gkill 以自签名证书的 HTTPS 运行时）
ko.RemoteInsecure=자체 서명 인증서 허용(gkill을 자체 서명 HTTPS로 실행 중일 때)
es.RemoteInsecure=Permitir un certificado autofirmado (si gkill funciona con HTTPS y un certificado autofirmado)
fr.RemoteInsecure=Autoriser un certificat auto-signé (si gkill fonctionne en HTTPS avec un certificat auto-signé)
de.RemoteInsecure=Selbstsigniertes Zertifikat zulassen (wenn gkill über HTTPS mit einem selbstsignierten Zertifikat läuft)
ja.RemoteErrorURL=URL を入力してください。
en.RemoteErrorURL=Enter a URL.
zh.RemoteErrorURL=请输入 URL。
ko.RemoteErrorURL=URL을 입력하세요.
es.RemoteErrorURL=Introduce una URL.
fr.RemoteErrorURL=Saisissez une URL.
de.RemoteErrorURL=Geben Sie eine URL ein.
ja.DestTitle=取り込み先
en.DestTitle=Where records go
zh.DestTitle=导入目标
ko.DestTitle=가져올 곳
es.DestTitle=Destino de los registros
fr.DestTitle=Destination des enregistrements
de.DestTitle=Importziel
ja.DestDescription=記録をどの利用者へ取り込むかを選んでください。後から変えると、変えた後に取り込む記録から新しい取り込み先に書き込みます（取り込み済みの記録は移しません）。
en.DestDescription=Choose which user receives the records. If you change this later, only records imported after the change go to the new destination (already imported records are not moved).
zh.DestDescription=请选择将记录导入到哪个用户。之后更改的话，只有更改后导入的记录才会进入新的导入目标（已导入的记录不会移动）。
ko.DestDescription=기록을 어느 사용자에게 가져올지 선택하세요. 나중에 바꾸면 바꾼 뒤에 가져오는 기록부터 새 위치로 들어갑니다(이미 가져온 기록은 옮기지 않습니다).
es.DestDescription=Elige qué usuario recibe los registros. Si lo cambias más adelante, solo los registros importados después del cambio irán al nuevo destino (los registros ya importados no se mueven).
fr.DestDescription=Choisissez l'utilisateur qui reçoit les enregistrements. Si vous modifiez ce choix plus tard, seuls les enregistrements importés après la modification iront vers la nouvelle destination (les enregistrements déjà importés ne sont pas déplacés).
de.DestDescription=Wählen Sie, welcher Benutzer die Aufzeichnungen erhält. Wenn Sie dies später ändern, gehen nur die nach der Änderung importierten Aufzeichnungen an das neue Ziel (bereits importierte Aufzeichnungen werden nicht verschoben).
ja.DestAuto=端末別の専用利用者へ（おすすめ。端末ごとに分かれ、ふだんの利用者からは「Auto」で始まる読み取り専用の記録として見える）
en.DestAuto=A separate user per device (recommended: kept apart per device and visible read-only from your usual user under names starting with "Auto")
zh.DestAuto=导入到每台设备专用的用户（推荐。按设备分开，平常使用的用户可以看到以“Auto”开头的只读记录）
ko.DestAuto=기기별 전용 사용자(권장. 기기마다 나뉘며, 평소 사용자에게서는 'Auto'로 시작하는 읽기 전용 기록으로 보입니다)
es.DestAuto=Un usuario aparte por dispositivo (recomendado: separado por dispositivo y visible en solo lectura desde tu usuario habitual con nombres que empiezan por "Auto")
fr.DestAuto=Un utilisateur distinct par appareil (recommandé : séparé par appareil et visible en lecture seule depuis votre utilisateur habituel sous des noms commençant par « Auto »)
de.DestAuto=Ein eigener Benutzer pro Gerät (empfohlen: nach Geräten getrennt und für Ihren üblichen Benutzer schreibgeschützt unter Namen sichtbar, die mit „Auto“ beginnen)
ja.DestExisting=今ある利用者へ（ふだんの記録と同じ場所に並ぶ。その利用者のパスワードが必要）
en.DestExisting=The existing user (shown together with your usual records; requires that user's password)
zh.DestExisting=导入到现有用户（与平常的记录放在一起。需要该用户的密码）
ko.DestExisting=기존 사용자(평소 기록과 같은 곳에 나란히 표시. 그 사용자의 비밀번호가 필요)
es.DestExisting=El usuario existente (se muestran junto a tus registros habituales; requiere la contraseña de ese usuario)
fr.DestExisting=L'utilisateur existant (affiché avec vos enregistrements habituels ; nécessite le mot de passe de cet utilisateur)
de.DestExisting=Ein vorhandener Benutzer (zusammen mit Ihren üblichen Aufzeichnungen; erfordert das Passwort dieses Benutzers)
ja.AdminTitle=gkill の管理者
en.AdminTitle=gkill administrator
zh.AdminTitle=gkill 管理员
ko.AdminTitle=gkill 관리자
es.AdminTitle=Administrador de gkill
fr.AdminTitle=Administrateur gkill
de.AdminTitle=gkill-Administrator
ja.AdminDescription=端末別の利用者を作り、ふだんの利用者に読み取り専用の記録を追加するため、gkill の管理者として1回だけログインします。管理者のパスワードは保存しません。
en.AdminDescription=To create the per-device user and add read-only records to your usual user, the installer signs in to gkill once as the administrator. The administrator password is not saved.
zh.AdminDescription=为了创建设备专用用户，并向平常使用的用户添加只读记录，将以 gkill 管理员身份登录一次。管理员密码不会保存。
ko.AdminDescription=기기별 사용자를 만들고 평소 사용자에게 읽기 전용 기록을 추가하기 위해 gkill 관리자로 한 번만 로그인합니다. 관리자 비밀번호는 저장하지 않습니다.
es.AdminDescription=Para crear el usuario por dispositivo y añadir registros de solo lectura a tu usuario habitual, el instalador inicia sesión una vez en gkill como administrador. La contraseña del administrador no se guarda.
fr.AdminDescription=Pour créer l'utilisateur par appareil et ajouter des enregistrements en lecture seule à votre utilisateur habituel, le programme d'installation se connecte une seule fois à gkill en tant qu'administrateur. Le mot de passe administrateur n'est pas enregistré.
de.AdminDescription=Um den gerätespezifischen Benutzer anzulegen und Ihrem üblichen Benutzer schreibgeschützte Aufzeichnungen hinzuzufügen, meldet sich das Installationsprogramm einmal als Administrator bei gkill an. Das Administratorpasswort wird nicht gespeichert.
ja.AdminDescriptionOptional=設定を変えるだけなら空欄のままで構いません（gkill 側は変更しません）。端末別の利用者を設定し直すときだけ入力してください（管理者として1回ログインし、パスワードは保存しません）。
en.AdminDescriptionOptional=Leave blank if you are only changing settings (gkill is not touched). To set up the per-device user again, sign in once as the administrator (the password is not saved).
zh.AdminDescriptionOptional=如果只是更改设置，可以留空（不会改动 gkill）。只有在需要重新配置设备专用用户时才填写（以管理员身份登录一次，密码不会保存）。
ko.AdminDescriptionOptional=설정만 바꾸는 경우에는 비워 두어도 됩니다(gkill은 건드리지 않습니다). 기기별 사용자를 다시 구성할 때만 입력하세요(관리자로 한 번 로그인하며 비밀번호는 저장하지 않습니다).
es.AdminDescriptionOptional=Déjalo en blanco si solo cambias la configuración (no se toca gkill). Para volver a preparar el usuario por dispositivo, inicia sesión una vez como administrador (la contraseña no se guarda).
fr.AdminDescriptionOptional=Laissez vide si vous modifiez seulement les paramètres (gkill n'est pas modifié). Pour reconfigurer l'utilisateur par appareil, connectez-vous une fois en tant qu'administrateur (le mot de passe n'est pas enregistré).
de.AdminDescriptionOptional=Lassen Sie das Feld leer, wenn Sie nur Einstellungen ändern (gkill wird nicht verändert). Füllen Sie es nur aus, wenn Sie den gerätespezifischen Benutzer neu einrichten möchten (einmalige Anmeldung als Administrator; das Passwort wird nicht gespeichert).
ja.AdminUser=管理者の利用者 ID:
en.AdminUser=Administrator user ID:
zh.AdminUser=管理员用户 ID:
ko.AdminUser=관리자 사용자 ID:
es.AdminUser=ID de usuario del administrador:
fr.AdminUser=ID de l'utilisateur administrateur :
de.AdminUser=Benutzer-ID des Administrators:
ja.AdminPassword=管理者のパスワード:
en.AdminPassword=Administrator password:
zh.AdminPassword=管理员密码:
ko.AdminPassword=관리자 비밀번호:
es.AdminPassword=Contraseña del administrador:
fr.AdminPassword=Mot de passe administrateur :
de.AdminPassword=Administratorpasswort:
ja.AdminMainUser=記録を見せる利用者（空なら、gkill にパスワードなしでログインする利用者）:
en.AdminMainUser=User who sees the records (blank: the user who signs in to gkill without a password):
zh.AdminMainUser=查看记录的用户（留空则为无需密码即可登录 gkill 的用户）:
ko.AdminMainUser=기록을 볼 사용자(비우면 gkill에 비밀번호 없이 로그인하는 사용자):
es.AdminMainUser=Usuario que ve los registros (en blanco: el usuario que inicia sesión en gkill sin contraseña):
fr.AdminMainUser=Utilisateur qui voit les enregistrements (vide : l'utilisateur qui se connecte à gkill sans mot de passe) :
de.AdminMainUser=Benutzer, der die Aufzeichnungen sieht (leer: der Benutzer, der sich ohne Passwort bei gkill anmeldet):
ja.AdminReset=管理者のパスワードが分からない（gkill のクイックインストールでインストールしたとき）。再設定してからログインする
en.AdminReset=I do not know the administrator password (gkill was installed with Quick). Reset it, then sign in
zh.AdminReset=不知道管理员密码（gkill 是用快速安装方式安装的）。重设后登录
ko.AdminReset=관리자 비밀번호를 모름(gkill을 빠른 설치로 설치한 경우). 재설정한 뒤 로그인
es.AdminReset=No sé la contraseña del administrador (gkill se instaló con la instalación rápida). Restablecerla e iniciar sesión
fr.AdminReset=Je ne connais pas le mot de passe administrateur (gkill a été installé en mode Rapide). Le réinitialiser, puis se connecter
de.AdminReset=Ich kenne das Administratorpasswort nicht (gkill wurde per Schnellinstallation installiert). Zurücksetzen, dann anmelden
ja.AdminResetConfirm=gkill の管理者のパスワードを、自動生成した新しいものに再設定します。新しいパスワードは保存も表示もしません（gkill のクイックインストールの直後と同じ状態になります）。%n%n後で gkill の管理画面にログインするときは、gkill のフォルダで「gkill_server reset_password <管理者の利用者 ID>」を実行して再設定してください。%n%n続けますか？
en.AdminResetConfirm=The gkill administrator password will be reset to a new one that nobody knows (the same state as right after a Quick install of gkill).%n%nTo open the gkill administration pages later, run "gkill_server reset_password <administrator user ID>" in the gkill folder to set it again.%n%nContinue?
zh.AdminResetConfirm=将把 gkill 管理员的密码重设为一个无人知晓的新密码（与 gkill 快速安装刚完成时的状态相同）。%n%n以后要进入 gkill 的管理页面时，请在 gkill 的文件夹中运行“gkill_server reset_password <管理员用户 ID>”重新设定。%n%n是否继续？
ko.AdminResetConfirm=gkill 관리자 비밀번호를 아무도 모르는 새 비밀번호로 재설정합니다(gkill을 빠른 설치한 직후와 같은 상태입니다).%n%n나중에 gkill 관리 화면에 들어가려면 gkill 폴더에서 "gkill_server reset_password <관리자 사용자 ID>"를 실행해 다시 설정하세요.%n%n계속하시겠습니까?
es.AdminResetConfirm=La contraseña del administrador de gkill se restablecerá a una nueva que nadie conoce (el mismo estado que justo después de una instalación rápida de gkill).%n%nPara entrar más adelante en las páginas de administración de gkill, ejecuta "gkill_server reset_password <ID de usuario del administrador>" en la carpeta de gkill para establecerla de nuevo.%n%n¿Continuar?
fr.AdminResetConfirm=Le mot de passe de l'administrateur gkill va être remplacé par un nouveau que personne ne connaît (le même état que juste après une installation Rapide de gkill).%n%nPour ouvrir plus tard les pages d'administration de gkill, exécutez « gkill_server reset_password <ID de l'utilisateur administrateur> » dans le dossier de gkill pour le redéfinir.%n%nContinuer ?
de.AdminResetConfirm=Das Passwort des gkill-Administrators wird auf ein neues zurückgesetzt, das niemand kennt (derselbe Zustand wie direkt nach einer Schnellinstallation von gkill).%n%nUm später die Verwaltungsseiten von gkill zu öffnen, führen Sie im gkill-Ordner „gkill_server reset_password <Benutzer-ID des Administrators>“ aus, um es neu festzulegen.%n%nFortfahren?
ja.AdminErrorPassword=管理者のパスワードを入力するか、「分からない」を選んでください。
en.AdminErrorPassword=Enter the administrator password, or choose "I do not know".
zh.AdminErrorPassword=请输入管理员密码，或选择“不知道”。
ko.AdminErrorPassword=관리자 비밀번호를 입력하거나 '모름'을 선택하세요.
es.AdminErrorPassword=Introduce la contraseña del administrador o elige "No sé la contraseña".
fr.AdminErrorPassword=Saisissez le mot de passe administrateur, ou choisissez « Je ne connais pas ».
de.AdminErrorPassword=Geben Sie das Administratorpasswort ein oder wählen Sie „Ich kenne das Administratorpasswort nicht“.
ja.AccountTitle=取り込み先の利用者
en.AccountTitle=User that receives the records
zh.AccountTitle=导入目标用户
ko.AccountTitle=기록을 받을 사용자
es.AccountTitle=Usuario que recibe los registros
fr.AccountTitle=Utilisateur qui reçoit les enregistrements
de.AccountTitle=Zielbenutzer
ja.AccountDescription=接続先の gkill の利用者を入力してください。パスワードは sha256 にして保存します。変えないときは空欄のままにしてください。パスワードが分からないときは、gkill のフォルダで「gkill_server reset_password <利用者 ID>」を実行して再設定してください。
en.AccountDescription=Enter the gkill user. The password is stored as a sha256 hash. Leave it blank to keep the saved one. If you do not know the password, run "gkill_server reset_password <user ID>" in the gkill folder to set it again.
zh.AccountDescription=请输入要连接的 gkill 的用户。密码以 sha256 形式保存。不重新输入时请留空。如果不知道密码，请在 gkill 的文件夹中运行“gkill_server reset_password <用户 ID>”重新设定。
ko.AccountDescription=연결할 gkill의 사용자를 입력하세요. 비밀번호는 sha256으로 변환해 저장합니다. 다시 입력하지 않으려면 비워 두세요. 비밀번호를 모르면 gkill 폴더에서 "gkill_server reset_password <사용자 ID>"를 실행해 다시 설정하세요.
es.AccountDescription=Introduce el usuario de gkill. La contraseña se guarda como hash sha256. Déjala en blanco para conservar la guardada. Si no sabes la contraseña, ejecuta "gkill_server reset_password <ID de usuario>" en la carpeta de gkill para establecerla de nuevo.
fr.AccountDescription=Saisissez l'utilisateur gkill. Le mot de passe est enregistré sous forme de hachage sha256. Laissez vide pour conserver celui déjà enregistré. Si vous ne connaissez pas le mot de passe, exécutez « gkill_server reset_password <ID d'utilisateur> » dans le dossier de gkill pour le redéfinir.
de.AccountDescription=Geben Sie den gkill-Benutzer ein. Das Passwort wird als sha256-Hash gespeichert. Lassen Sie es leer, um das gespeicherte Passwort zu behalten. Wenn Sie das Passwort nicht kennen, führen Sie im gkill-Ordner „gkill_server reset_password <Benutzer-ID>“ aus, um es neu festzulegen.
ja.AccountUser=利用者 ID:
en.AccountUser=User ID:
zh.AccountUser=用户 ID:
ko.AccountUser=사용자 ID:
es.AccountUser=ID de usuario:
fr.AccountUser=ID d'utilisateur :
de.AccountUser=Benutzer-ID:
ja.AccountPassword=パスワード:
en.AccountPassword=Password:
zh.AccountPassword=密码:
ko.AccountPassword=비밀번호:
es.AccountPassword=Contraseña:
fr.AccountPassword=Mot de passe :
de.AccountPassword=Passwort:
ja.AccountPrefix=端末別の利用者のプレフィックス（例: myuser_auto_）:
en.AccountPrefix=Prefix of the per-device users (for example myuser_auto_):
zh.AccountPrefix=设备专用用户的前缀（例: myuser_auto_）:
ko.AccountPrefix=기기별 사용자의 접두사(예: myuser_auto_):
es.AccountPrefix=Prefijo de los usuarios por dispositivo (por ejemplo myuser_auto_):
fr.AccountPrefix=Préfixe des utilisateurs par appareil (par exemple myuser_auto_) :
de.AccountPrefix=Präfix der gerätespezifischen Benutzer (z. B. myuser_auto_):
ja.AccountAutoPassword=端末別の利用者の共通のパスワード:
en.AccountAutoPassword=Shared password of the per-device users:
zh.AccountAutoPassword=设备专用用户的共用密码:
ko.AccountAutoPassword=기기별 사용자의 공통 비밀번호:
es.AccountAutoPassword=Contraseña común de los usuarios por dispositivo:
fr.AccountAutoPassword=Mot de passe commun des utilisateurs par appareil :
de.AccountAutoPassword=Gemeinsames Passwort der gerätespezifischen Benutzer:
ja.AccountErrorUser=利用者 ID（またはプレフィックス）を入力してください。
en.AccountErrorUser=Enter a user ID (or a prefix).
zh.AccountErrorUser=请输入用户 ID（或前缀）。
ko.AccountErrorUser=사용자 ID(또는 접두사)를 입력하세요.
es.AccountErrorUser=Introduce un ID de usuario (o un prefijo).
fr.AccountErrorUser=Saisissez un ID d'utilisateur (ou un préfixe).
de.AccountErrorUser=Geben Sie eine Benutzer-ID (oder ein Präfix) ein.
ja.AccountErrorPassword=パスワードを入力してください。
en.AccountErrorPassword=Enter a password.
zh.AccountErrorPassword=请输入密码。
ko.AccountErrorPassword=비밀번호를 입력하세요.
es.AccountErrorPassword=Introduce una contraseña.
fr.AccountErrorPassword=Saisissez un mot de passe.
de.AccountErrorPassword=Geben Sie ein Passwort ein.
ja.CollectTitle=集める記録
en.CollectTitle=What to collect
zh.CollectTitle=收集的记录
ko.CollectTitle=수집할 기록
es.CollectTitle=Qué recopilar
fr.CollectTitle=Éléments à collecter
de.CollectTitle=Zu erfassende Daten
ja.CollectDescription=集める記録を選んでください。後から「設定を変える」で変えられます。
en.CollectDescription=Choose what to collect. You can change this later with "Change settings".
zh.CollectDescription=请选择要收集的记录。之后可以通过“更改设置”修改。
ko.CollectDescription=수집할 기록을 선택하세요. 나중에 '설정 변경'에서 바꿀 수 있습니다.
es.CollectDescription=Elige qué recopilar. Puedes cambiarlo más adelante con "Cambiar la configuración".
fr.CollectDescription=Choisissez les éléments à collecter. Vous pourrez les modifier plus tard avec « Modifier les paramètres ».
de.CollectDescription=Wählen Sie, was erfasst werden soll. Sie können dies später über „Einstellungen ändern“ anpassen.
ja.CollectSession=端末の利用（ロック・解除・ログオン・電源。常に記録します）
en.CollectSession=Device use (lock, unlock, sign-in, power; always recorded)
zh.CollectSession=设备使用（锁定、解锁、登录、电源。始终记录）
ko.CollectSession=기기 사용(잠금, 잠금 해제, 로그온, 전원. 항상 기록합니다)
es.CollectSession=Uso del dispositivo (bloqueo, desbloqueo, inicio de sesión, energía; siempre se registra)
fr.CollectSession=Utilisation de l'appareil (verrouillage, déverrouillage, ouverture de session, alimentation ; toujours enregistré)
de.CollectSession=Gerätenutzung (Sperren, Entsperren, Anmeldung, Energie; wird immer erfasst)
ja.CollectApp=アプリの利用（操作したウィンドウ）
en.CollectApp=App use (windows you operated)
zh.CollectApp=应用使用（操作过的窗口）
ko.CollectApp=앱 사용(조작한 창)
es.CollectApp=Uso de aplicaciones (ventanas que usaste)
fr.CollectApp=Utilisation des applications (fenêtres que vous avez utilisées)
de.CollectApp=App-Nutzung (bediente Fenster)
ja.CollectWifi=Wi-Fi（接続したネットワーク名。Windows の位置情報の許可が必要です）
en.CollectWifi=Wi-Fi (network names; requires Windows location permission)
zh.CollectWifi=Wi-Fi（连接的网络名称。需要 Windows 的位置信息权限）
ko.CollectWifi=Wi-Fi(연결한 네트워크 이름. Windows 위치 권한이 필요합니다)
es.CollectWifi=Wi-Fi (nombres de red; requiere el permiso de ubicación de Windows)
fr.CollectWifi=Wi-Fi (noms des réseaux connectés ; nécessite l'autorisation de localisation de Windows)
de.CollectWifi=Wi-Fi (Namen der verbundenen Netzwerke; erfordert die Standortberechtigung von Windows)
ja.CollectBluetooth=Bluetooth（接続した機器）
en.CollectBluetooth=Bluetooth (connected devices)
zh.CollectBluetooth=Bluetooth（连接的设备）
ko.CollectBluetooth=Bluetooth(연결한 기기)
es.CollectBluetooth=Bluetooth (dispositivos conectados)
fr.CollectBluetooth=Bluetooth (appareils connectés)
de.CollectBluetooth=Bluetooth (verbundene Geräte)
ja.CollectCharging=充電
en.CollectCharging=Charging
zh.CollectCharging=充电
ko.CollectCharging=충전
es.CollectCharging=Carga
fr.CollectCharging=Recharge
de.CollectCharging=Laden
ja.CollectScreenshot=スクリーンショット
en.CollectScreenshot=Screenshots
zh.CollectScreenshot=截图
ko.CollectScreenshot=스크린샷
es.CollectScreenshot=Capturas de pantalla
fr.CollectScreenshot=Captures d'écran
de.CollectScreenshot=Screenshots
ja.CollectBrowsing=Chrome の閲覧（拡張機能を入れたとき）
en.CollectBrowsing=Chrome browsing (with the extension)
zh.CollectBrowsing=Chrome 浏览（安装扩展程序时）
ko.CollectBrowsing=Chrome 탐색 기록(확장 프로그램을 설치한 경우)
es.CollectBrowsing=Navegación en Chrome (con la extensión)
fr.CollectBrowsing=Navigation dans Chrome (avec l'extension)
de.CollectBrowsing=Besuchte Seiten in Chrome (mit der Erweiterung)
ja.CollectPlayback=Chrome の動画の再生（拡張機能を入れたとき）
en.CollectPlayback=Chrome video playback (with the extension)
zh.CollectPlayback=Chrome 视频播放（安装扩展程序时）
ko.CollectPlayback=Chrome 동영상 재생(확장 프로그램을 설치한 경우)
es.CollectPlayback=Reproducción de vídeo en Chrome (con la extensión)
fr.CollectPlayback=Lecture de vidéos dans Chrome (avec l'extension)
de.CollectPlayback=Videowiedergabe in Chrome (mit der Erweiterung)
ja.SettingsTitle=収集の設定
en.SettingsTitle=Collection settings
zh.SettingsTitle=收集设置
ko.SettingsTitle=수집 설정
es.SettingsTitle=Configuración de la recopilación
fr.SettingsTitle=Paramètres de collecte
de.SettingsTitle=Erfassungseinstellungen
ja.SettingsDescription=端末名は記録に含まれるので、一度決めたら変えられません。
en.SettingsDescription=The device name is stamped on every record, so it cannot be changed once set.
zh.SettingsDescription=设备名会记录在每条记录中，一旦确定便无法更改。
ko.SettingsDescription=기기 이름은 기록에 새겨지므로 한 번 정하면 바꿀 수 없습니다.
es.SettingsDescription=El nombre del dispositivo queda grabado en cada registro, así que no se puede cambiar una vez establecido.
fr.SettingsDescription=Le nom de l'appareil est inscrit dans chaque enregistrement : il ne peut plus être modifié une fois défini.
de.SettingsDescription=Der Gerätename wird in jede Aufzeichnung geschrieben und kann daher nach der Festlegung nicht mehr geändert werden.
ja.SettingsDevice=端末名（英数字。_ は使えません）:
en.SettingsDevice=Device name (letters and digits; no _):
zh.SettingsDevice=设备名（字母和数字。不能使用 _）:
ko.SettingsDevice=기기 이름(영문자와 숫자. _는 사용할 수 없음):
es.SettingsDevice=Nombre del dispositivo (letras y dígitos; sin _):
fr.SettingsDevice=Nom de l'appareil (lettres et chiffres ; _ interdit) :
de.SettingsDevice=Gerätename (Buchstaben und Ziffern; kein _):
ja.SettingsUsageTitle=端末の利用の記録のタイトル（空ならデフォルト）:
en.SettingsUsageTitle=Title of the device-use records (blank for the default):
zh.SettingsUsageTitle=设备使用记录的标题（留空则使用默认值）:
ko.SettingsUsageTitle=기기 사용 기록의 제목(비우면 기본값):
es.SettingsUsageTitle=Título de los registros de uso del dispositivo (en blanco: el predeterminado):
fr.SettingsUsageTitle=Titre des enregistrements d'utilisation de l'appareil (vide pour la valeur par défaut) :
de.SettingsUsageTitle=Titel der Aufzeichnungen zur Gerätenutzung (leer für Standard):
ja.SettingsInterval=スクリーンショットの間隔（例: 1h・30m）:
en.SettingsInterval=Screenshot interval (for example 1h, 30m):
zh.SettingsInterval=截图间隔（例: 1h、30m）:
ko.SettingsInterval=스크린샷 간격(예: 1h, 30m):
es.SettingsInterval=Intervalo de capturas de pantalla (por ejemplo 1h, 30m):
fr.SettingsInterval=Intervalle des captures d'écran (par exemple 1h, 30m) :
de.SettingsInterval=Screenshot-Intervall (z. B. 1h, 30m):
ja.SettingsImportTime=毎日の取り込みの時刻（HH:MM）:
en.SettingsImportTime=Daily import time (HH:MM):
zh.SettingsImportTime=每天导入的时间（HH:MM）:
ko.SettingsImportTime=매일 가져오기 시각(HH:MM):
es.SettingsImportTime=Hora de la importación diaria (HH:MM):
fr.SettingsImportTime=Heure de l'importation quotidienne (HH:MM) :
de.SettingsImportTime=Tägliche Importzeit (HH:MM):
ja.SettingsPort=Chrome 拡張の受信ポート:
en.SettingsPort=Port for the Chrome extension:
zh.SettingsPort=Chrome 扩展程序的接收端口:
ko.SettingsPort=Chrome 확장 프로그램 수신 포트:
es.SettingsPort=Puerto para la extensión de Chrome:
fr.SettingsPort=Port de réception de l'extension Chrome :
de.SettingsPort=Port für die Chrome-Erweiterung:
ja.SettingsErrorDevice=端末名を入力してください。
en.SettingsErrorDevice=Enter a device name.
zh.SettingsErrorDevice=请输入设备名。
ko.SettingsErrorDevice=기기 이름을 입력하세요.
es.SettingsErrorDevice=Introduce un nombre de dispositivo.
fr.SettingsErrorDevice=Saisissez un nom d'appareil.
de.SettingsErrorDevice=Geben Sie einen Gerätenamen ein.
ja.MaintTitle=gkill_autolog はインストール済みです
en.MaintTitle=gkill_autolog is already installed
zh.MaintTitle=gkill_autolog 已安装
ko.MaintTitle=gkill_autolog가 이미 설치되어 있습니다
es.MaintTitle=gkill_autolog ya está instalado
fr.MaintTitle=gkill_autolog est déjà installé
de.MaintTitle=gkill_autolog ist bereits installiert
ja.MaintDescription=インストール済みのバージョン: %1%nこのインストーラーのバージョン: %2%n%n何をしますか？
en.MaintDescription=Installed version: %1%nThis installer: %2%n%nWhat do you want to do?
zh.MaintDescription=已安装的版本: %1%n此安装程序的版本: %2%n%n要做什么？
ko.MaintDescription=설치된 버전: %1%n이 설치 프로그램의 버전: %2%n%n무엇을 하시겠습니까?
es.MaintDescription=Versión instalada: %1%nVersión de este instalador: %2%n%n¿Qué quieres hacer?
fr.MaintDescription=Version installée : %1%nVersion de ce programme d'installation : %2%n%nQue voulez-vous faire ?
de.MaintDescription=Installierte Version: %1%nVersion dieses Installationsprogramms: %2%n%nWas möchten Sie tun?
ja.MaintRepair=修復する（同じバージョンを入れ直す。設定と記録はそのまま）
en.MaintRepair=Repair (reinstall the same version; settings and records are kept)
zh.MaintRepair=修复（重新安装相同版本。设置和记录保持不变）
ko.MaintRepair=복구(같은 버전을 다시 설치. 설정과 기록은 그대로)
es.MaintRepair=Reparar (reinstalar la misma versión; la configuración y los registros se conservan)
fr.MaintRepair=Réparer (réinstaller la même version ; les paramètres et les enregistrements sont conservés)
de.MaintRepair=Reparieren (dieselbe Version neu installieren; Einstellungen und Aufzeichnungen bleiben erhalten)
ja.MaintUpdate=バージョン %1 へ更新する（設定と記録はそのまま）
en.MaintUpdate=Update to version %1 (settings and records are kept)
zh.MaintUpdate=更新到版本 %1（设置和记录保持不变）
ko.MaintUpdate=버전 %1(으)로 업데이트(설정과 기록은 그대로)
es.MaintUpdate=Actualizar a la versión %1 (la configuración y los registros se conservan)
fr.MaintUpdate=Mettre à jour vers la version %1 (les paramètres et les enregistrements sont conservés)
de.MaintUpdate=Auf Version %1 aktualisieren (Einstellungen und Aufzeichnungen bleiben erhalten)
ja.MaintSettings=設定を変える（接続先の gkill・取り込み先・集める記録・収集の設定）
en.MaintSettings=Change settings (gkill to connect to, where records go, what to collect, collection settings)
zh.MaintSettings=更改设置（要连接的 gkill、导入目标、收集的记录、收集设置）
ko.MaintSettings=설정 변경(연결할 gkill, 가져올 곳, 수집할 기록, 수집 설정)
es.MaintSettings=Cambiar la configuración (gkill al que conectarse, destino de los registros, qué recopilar, configuración de la recopilación)
fr.MaintSettings=Modifier les paramètres (gkill auquel se connecter, destination des enregistrements, éléments à collecter, paramètres de collecte)
de.MaintSettings=Einstellungen ändern (zu verbindendes gkill, Importziel, zu erfassende Daten, Erfassungseinstellungen)
ja.MaintUninstall=アンインストールする
en.MaintUninstall=Uninstall
zh.MaintUninstall=卸载
ko.MaintUninstall=제거
es.MaintUninstall=Desinstalar
fr.MaintUninstall=Désinstaller
de.MaintUninstall=Deinstallieren
ja.DetectFailed=今の設定を読めませんでした。デフォルトの値で画面を表示します。
en.DetectFailed=Could not read the current settings. The pages show the default values.
zh.DetectFailed=无法读取当前设置。将以默认值显示页面。
ko.DetectFailed=현재 설정을 읽지 못했습니다. 기본값으로 화면을 표시합니다.
es.DetectFailed=No se pudo leer la configuración actual. Las páginas muestran los valores predeterminados.
fr.DetectFailed=Impossible de lire les paramètres actuels. Les pages affichent les valeurs par défaut.
de.DetectFailed=Die aktuellen Einstellungen konnten nicht gelesen werden. Die Seiten zeigen die Standardwerte.
ja.StopFailed=動いている gkill_autolog を止められませんでした。タスクトレイのアイコンから「収集を止める」を選んでから、もう一度実行してください。
en.StopFailed=Could not stop the running gkill_autolog. Choose "Stop collecting" from the notification area icon, then run the installer again.
zh.StopFailed=无法停止正在运行的 gkill_autolog。请从系统托盘图标中选择“停止收集”，然后再次运行。
ko.StopFailed=실행 중인 gkill_autolog를 중지하지 못했습니다. 알림 영역 아이콘에서 '수집 중지'를 선택한 뒤 다시 실행하세요.
es.StopFailed=No se pudo detener el gkill_autolog en ejecución. Elige "Detener la recopilación" en el icono del área de notificación y vuelve a ejecutar el instalador.
fr.StopFailed=Impossible d'arrêter gkill_autolog en cours d'exécution. Choisissez « Arrêter la collecte » depuis l'icône de la zone de notification, puis relancez le programme d'installation.
de.StopFailed=Das laufende gkill_autolog konnte nicht beendet werden. Wählen Sie über das Symbol im Infobereich „Erfassung beenden“ und führen Sie das Installationsprogramm dann erneut aus.
ja.RunningSetup=gkill_autolog を設定しています（gkill への接続・タスクの登録）...
en.RunningSetup=Setting up gkill_autolog (connecting to gkill, registering tasks)...
zh.RunningSetup=正在设置 gkill_autolog（连接 gkill、注册任务）...
ko.RunningSetup=gkill_autolog를 설정하는 중(gkill에 연결, 작업 등록)...
es.RunningSetup=Configurando gkill_autolog (conectando con gkill, registrando tareas)...
fr.RunningSetup=Configuration de gkill_autolog (connexion à gkill, enregistrement des tâches)...
de.RunningSetup=gkill_autolog wird eingerichtet (Verbindung mit gkill, Aufgaben registrieren)...
ja.SetupFailed=gkill_autolog の設定に失敗しました。%n%n%1%nファイルのコピーは終わっています。gkill を起動してから、このインストーラーをもう一度実行してください。
en.SetupFailed=Setting up gkill_autolog failed.%n%n%1%nThe files are installed. Start gkill, then run this installer again.
zh.SetupFailed=gkill_autolog 设置失败。%n%n%1%n文件已安装。请启动 gkill，然后再次运行此安装程序。
ko.SetupFailed=gkill_autolog 설정에 실패했습니다.%n%n%1%n파일은 설치되었습니다. gkill을 실행한 뒤 이 설치 프로그램을 다시 실행하세요.
es.SetupFailed=No se pudo configurar gkill_autolog.%n%n%1%nLos archivos están instalados. Inicia gkill y vuelve a ejecutar este instalador.
fr.SetupFailed=La configuration de gkill_autolog a échoué.%n%n%1%nLes fichiers sont installés. Démarrez gkill, puis relancez ce programme d'installation.
de.SetupFailed=Die Einrichtung von gkill_autolog ist fehlgeschlagen.%n%n%1%nDie Dateien sind installiert. Starten Sie gkill und führen Sie dieses Installationsprogramm dann erneut aus.
ja.FinishedText=gkill_autolog はタスクトレイ（画面の右下。隠れているときは ^ の中）に常駐して記録を集めます。アイコンを右クリックすると、状況・今すぐ取り込む・設定を変える・収集を止める、を選べます。
en.FinishedText=gkill_autolog runs in the notification area (bottom right; look inside ^ if hidden) and collects records. Right-click the icon to see the status, import now, change settings or stop collecting.
zh.FinishedText=gkill_autolog 会常驻在系统托盘（屏幕右下角。隐藏时在 ^ 中）收集记录。右键单击图标，可以选择查看状态、立即导入、更改设置、停止收集。
ko.FinishedText=gkill_autolog는 알림 영역(화면 오른쪽 아래. 숨겨져 있으면 ^ 안)에 상주하며 기록을 수집합니다. 아이콘을 마우스 오른쪽 버튼으로 클릭하면 상태 보기, 지금 가져오기, 설정 변경, 수집 중지를 선택할 수 있습니다.
es.FinishedText=gkill_autolog se ejecuta en el área de notificación (abajo a la derecha; si está oculto, mira dentro de ^) y recopila registros. Haz clic derecho en el icono para ver el estado, importar ahora, cambiar la configuración o detener la recopilación.
fr.FinishedText=gkill_autolog s'exécute dans la zone de notification (en bas à droite ; regardez sous ^ s'il est masqué) et collecte les enregistrements. Faites un clic droit sur l'icône pour afficher l'état, importer maintenant, modifier les paramètres ou arrêter la collecte.
de.FinishedText=gkill_autolog läuft im Infobereich (unten rechts; falls ausgeblendet, unter ^) und erfasst Aufzeichnungen. Klicken Sie mit der rechten Maustaste auf das Symbol, um den Status anzuzeigen, jetzt zu importieren, die Einstellungen zu ändern oder die Erfassung zu beenden.
ja.FinishedChrome=Chrome の閲覧と再生を記録するには、拡張機能を読み込んでください:%n  1. Chrome で chrome://extensions を開き、右上の「デベロッパー モード」をオンにする%n  2.「パッケージ化されていない拡張機能を読み込む」で、下の欄のフォルダを選ぶ%n設定は拡張機能が自動で読みます（トークンを貼り付ける必要はありません）。
en.FinishedChrome=To record Chrome browsing and playback, load the extension:%n  1. Open chrome://extensions in Chrome and turn on "Developer mode" (top right)%n  2. Click "Load unpacked" and choose the folder shown below%nThe extension reads its settings automatically (no token to paste).
zh.FinishedChrome=要记录 Chrome 的浏览和播放，请加载扩展程序:%n  1. 在 Chrome 中打开 chrome://extensions，开启右上角的“开发者模式”%n  2. 点击“加载已解压的扩展程序”，选择下方栏中的文件夹%n扩展程序会自动读取设置（无需粘贴令牌）。
ko.FinishedChrome=Chrome 탐색과 재생을 기록하려면 확장 프로그램을 로드하세요:%n  1. Chrome에서 chrome://extensions 를 열고 오른쪽 위의 '개발자 모드'를 켭니다%n  2. '압축해제된 확장 프로그램을 로드합니다'에서 아래 칸의 폴더를 선택합니다%n설정은 확장 프로그램이 자동으로 읽습니다(토큰을 붙여 넣을 필요가 없습니다).
es.FinishedChrome=Para registrar la navegación y la reproducción en Chrome, carga la extensión:%n  1. Abre chrome://extensions en Chrome y activa "Modo de desarrollador" (arriba a la derecha)%n  2. Haz clic en "Cargar descomprimida" y elige la carpeta que se muestra abajo%nLa extensión lee su configuración automáticamente (no hay que pegar ningún token).
fr.FinishedChrome=Pour enregistrer la navigation et la lecture dans Chrome, chargez l'extension :%n  1. Ouvrez chrome://extensions dans Chrome et activez « Mode développeur » (en haut à droite)%n  2. Cliquez sur « Charger l'extension non empaquetée » et choisissez le dossier indiqué ci-dessous%nL'extension lit ses paramètres automatiquement (aucun jeton à coller).
de.FinishedChrome=Um besuchte Seiten und die Wiedergabe in Chrome zu erfassen, laden Sie die Erweiterung:%n  1. Öffnen Sie chrome://extensions in Chrome und aktivieren Sie oben rechts den „Entwicklermodus“%n  2. Klicken Sie auf „Entpackte Erweiterung laden“ und wählen Sie den unten angezeigten Ordner%nDie Erweiterung liest ihre Einstellungen automatisch (kein Token einzufügen).
ja.FinishedLegacy=手動で登録した gkill_autolog のタスクを、このインストールのものに置き換えました。同期スクリプトなどから作業ツリーの run_import.ps1 を呼んでいるなら、呼び出しをやめるか、AUTOLOG_EXE をインストールした autolog.exe に変えてください（2つの autolog が同じ記録を扱わないように）。
en.FinishedLegacy=The manually registered gkill_autolog tasks were replaced by this installation. If a sync script calls run_import.ps1 from a working tree, remove that call or point AUTOLOG_EXE to the installed autolog.exe (so that two autologs do not handle the same records).
zh.FinishedLegacy=已将手动安装的 gkill_autolog 任务替换为本次安装的任务。如果同步脚本等从工作树调用 run_import.ps1，请删除该调用，或将 AUTOLOG_EXE 指向已安装的 autolog.exe（以免两个 autolog 处理同一份记录）。
ko.FinishedLegacy=수동으로 설치한 gkill_autolog 작업을 이 설치의 작업으로 바꿨습니다. 동기화 스크립트 등에서 작업 트리의 run_import.ps1을 호출하고 있다면, 그 호출을 없애거나 AUTOLOG_EXE를 설치된 autolog.exe로 지정하세요(두 autolog가 같은 기록을 다루지 않도록).
es.FinishedLegacy=Las tareas de gkill_autolog registradas a mano se han sustituido por las de esta instalación. Si un script de sincronización llama a run_import.ps1 desde un árbol de trabajo, quita esa llamada o haz que AUTOLOG_EXE apunte al autolog.exe instalado (para que dos autolog no manejen los mismos registros).
fr.FinishedLegacy=Les tâches gkill_autolog enregistrées à la main ont été remplacées par cette installation. Si un script de synchronisation appelle run_import.ps1 depuis un arbre de travail, supprimez cet appel ou faites pointer AUTOLOG_EXE vers l'autolog.exe installé (afin que deux autolog ne traitent pas les mêmes enregistrements).
de.FinishedLegacy=Die von Hand registrierten Aufgaben von gkill_autolog wurden durch diese Installation ersetzt. Falls ein Synchronisationsskript run_import.ps1 aus einem Arbeitsverzeichnis aufruft, entfernen Sie diesen Aufruf oder lassen Sie AUTOLOG_EXE auf die installierte autolog.exe zeigen (damit nicht zwei autologs dieselben Aufzeichnungen verarbeiten).
ja.OpenExtFolder=Chrome 拡張機能のフォルダを開く
en.OpenExtFolder=Open the Chrome extension folder
zh.OpenExtFolder=打开 Chrome 扩展程序的文件夹
ko.OpenExtFolder=Chrome 확장 프로그램 폴더 열기
es.OpenExtFolder=Abrir la carpeta de la extensión de Chrome
fr.OpenExtFolder=Ouvrir le dossier de l'extension Chrome
de.OpenExtFolder=Ordner der Chrome-Erweiterung öffnen
ja.OpenChromeExtensions=Chrome の拡張機能の画面を開く
en.OpenChromeExtensions=Open the Chrome extensions page
zh.OpenChromeExtensions=打开 Chrome 的扩展程序页面
ko.OpenChromeExtensions=Chrome 확장 프로그램 화면 열기
es.OpenChromeExtensions=Abrir la página de extensiones de Chrome
fr.OpenChromeExtensions=Ouvrir la page des extensions de Chrome
de.OpenChromeExtensions=Erweiterungsseite von Chrome öffnen
ja.DeleteDataConfirm=記録データ（%1）も消しますか？%n%n「いいえ」なら残します。消すと元に戻せません。
en.DeleteDataConfirm=Also delete the collected records (%1)?%n%nChoose No to keep them. Deleting cannot be undone.
zh.DeleteDataConfirm=是否也删除记录数据（%1）？%n%n选择“否”则保留。删除后无法恢复。
ko.DeleteDataConfirm=수집한 기록 데이터(%1)도 삭제하시겠습니까?%n%n'아니요'를 선택하면 남겨 둡니다. 삭제하면 되돌릴 수 없습니다.
es.DeleteDataConfirm=¿Eliminar también los registros recopilados (%1)?%n%nElige No para conservarlos. La eliminación no se puede deshacer.
fr.DeleteDataConfirm=Supprimer aussi les enregistrements collectés (%1) ?%n%nChoisissez Non pour les conserver. La suppression est irréversible.
de.DeleteDataConfirm=Auch die erfassten Aufzeichnungen (%1) löschen?%n%nWählen Sie „Nein“, um sie zu behalten. Das Löschen kann nicht rückgängig gemacht werden.
ja.UninstallChromeNote=Chrome の拡張機能は Chrome の拡張機能の画面から外してください。gkill に取り込んだ記録と、gkill の利用者は変更しません。
en.UninstallChromeNote=Remove the Chrome extension from the Chrome extensions page. Records already imported into gkill and gkill users are not touched.
zh.UninstallChromeNote=请在 Chrome 的扩展程序页面中移除 Chrome 扩展程序。不会改动已导入 gkill 的记录和 gkill 的用户。
ko.UninstallChromeNote=Chrome 확장 프로그램은 Chrome 확장 프로그램 화면에서 제거하세요. gkill에 가져온 기록과 gkill 사용자는 건드리지 않습니다.
es.UninstallChromeNote=Quita la extensión de Chrome desde la página de extensiones de Chrome. No se tocan los registros ya importados en gkill ni los usuarios de gkill.
fr.UninstallChromeNote=Retirez l'extension Chrome depuis la page des extensions de Chrome. Les enregistrements déjà importés dans gkill et les utilisateurs gkill ne sont pas modifiés.
de.UninstallChromeNote=Entfernen Sie die Chrome-Erweiterung über die Erweiterungsseite von Chrome. Bereits in gkill importierte Aufzeichnungen und gkill-Benutzer bleiben unverändert.

[Files]
Source: "{#BuildDir}\autolog.exe"; DestDir: "{app}"; Flags: ignoreversion
Source: "{#BuildDir}\autologw.exe"; DestDir: "{app}"; Flags: ignoreversion
Source: "{#BuildDir}\LICENSE.txt"; DestDir: "{app}"; Flags: ignoreversion
Source: "{#BuildDir}\LICENSES_DEPENDENCE.txt"; DestDir: "{app}"; Flags: ignoreversion
Source: "{#BuildDir}\chrome_ext\*"; DestDir: "{app}\chrome_ext"; Flags: ignoreversion recursesubdirs
; トレイの「設定を変える」から起動するインストーラーのコピー。コピーから動いているときは自分自身を上書きしない
Source: "{srcexe}"; DestDir: "{app}"; DestName: "autolog_setup.exe"; Flags: external ignoreversion; Check: NotRunningFromInstalledCopy

[Registry]
; 親のキーも、ほかに何も無ければアンインストールで消す
Root: HKCU; Subkey: "Software\gkill_autolog"; Flags: uninsdeletekeyifempty
Root: HKCU; Subkey: "Software\gkill_autolog\installer"; ValueType: string; ValueName: "AutologHomeDir"; ValueData: "{code:GetAutologHomeDir}"; Flags: uninsdeletekey
; アンインストールで同じタスクを消すため（試験用のプレフィックスで入れたものを、本番のプレフィックスで消しに行かない）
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
// （[UninstallRun] はレジストリを消す前に実行される）。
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

// detect の出力（key=value の行）から値を取り出す。無ければ空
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

// これから入れるバージョンの autolog.exe を {tmp} に出し、setup detect で画面の初期値をもらう（判定は detect が持つ）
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
  // 「端末の利用」は外せない（collector_start / collector_stop が他の記録の区間を閉じる基準）
  CollectPage.CheckListBox.ItemEnabled[0] := False;

  SettingsPage := CreateInputQueryPage(CollectPage.ID, CustomMessage('SettingsTitle'), CustomMessage('SettingsDescription'), '');
  SettingsPage.Add(CustomMessage('SettingsDevice'), False);
  SettingsPage.Add(CustomMessage('SettingsUsageTitle'), False);
  SettingsPage.Add(CustomMessage('SettingsInterval'), False);
  SettingsPage.Add(CustomMessage('SettingsImportTime'), False);
  SettingsPage.Add(CustomMessage('SettingsPort'), False);

  // 画面の初期値は detect がまとめて出す（今の設定・手動で入れた環境・同じ PC の gkill から）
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

// 設定の画面（接続先〜収集の設定）を出すか。初回のカスタムと、保守の「設定を変える」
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

// 取り込み先が端末別の専用利用者か（デフォルト）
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

// 利用者 ID とパスワード（またはプレフィックスと共通のパスワード）の画面を出すか。同じ PC の端末別の専用利用者では出さない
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

// Chrome が入っているか。chrome.exe は App Paths の登録で見つかるので、同じ場所を見る
// （無い PC で「拡張機能の画面を開く」を選ぶと、ShellExecuteEx のエラーダイアログが出て完了画面が閉じられなくなる）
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
    // 取り込み先で欄の意味が変わる（今ある利用者: ID とパスワード / 端末別: プレフィックスと共通のパスワード）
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
    // 保存済みのパスワードを使い続けられるのは、同じ利用者（同じプレフィックス）のままのときだけ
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

// ファイルをコピーする前に、動いている常駐を止める（動いたままだと exe を上書きできない）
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

  // 画面の言語（[Languages] の名前）。setup apply は config.env に言語が無いときだけ書き、エラーもこの言語で返す
  AddLine('language', ActiveLanguage);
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

// 記録データを消すかは利用者に聞く（デフォルトは残す。無人のアンインストールでも残す）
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
