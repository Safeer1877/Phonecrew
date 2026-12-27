package main

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// The ready-made checks know an app by the words on its screens. These are the
// words in English, as a pattern, and in other languages.
type words struct {
	english *regexp.Regexp
	whole   bool // the other words are all there is, not only a part
	others  []string
}

func (w words) in(text string) bool {
	text = strings.TrimSpace(text)
	if w.english.MatchString(text) {
		return true
	}
	text = strings.ToLower(text)
	if w.whole {
		text = strings.TrimSpace(nowWords.ReplaceAllString(text, " "))
	}
	return slices.ContainsFunc(w.others, func(word string) bool { return text == word || !w.whole && hasWord(text, word) })
}

// nowWords don't change what a button does, as in "Jetzt anmelden".
var nowWords = regexp.MustCompile(`^(jetzt|hier|nu)\s|\s(maintenant|ici|ahora|aquí|agora|aqui|ora|qui|nu|teraz|şimdi|сейчас|зараз|acum)$|[!.→›»]+$`)

// hasWord looks for a word at the start of one, because "ring" is no part of
// "monitoring". Short ones have to be the whole word, longer ones can go on, as in
// "speichern" for "speicher". A hyphen at the end lets a short one go on too.
// Languages that write without spaces, or join small words to others, match
// anywhere.
func hasWord(text, word string) bool {
	first, _ := utf8.DecodeRuneInString(word)
	if !unicode.In(first, unicode.Latin, unicode.Greek, unicode.Cyrillic) {
		return strings.Contains(text, word)
	}
	word, goesOn := strings.CutSuffix(word, "-")
	whole := !goesOn && utf8.RuneCountInString(word) <= 5
	for from := 0; ; {
		at := strings.Index(text[from:], word)
		if at < 0 {
			return false
		}
		at += from
		end := at + len(word)
		before, _ := utf8.DecodeLastRuneInString(text[:at])
		after, _ := utf8.DecodeRuneInString(text[end:])
		if !unicode.IsLetter(before) && !(whole && unicode.IsLetter(after)) {
			return true
		}
		from = end
	}
}

func pattern(p string) *regexp.Regexp { return regexp.MustCompile(`(?i)` + p) }

// signInWords stand on the button that signs in, or that leads there.
var signInWords = []string{
	"anmelden", "einloggen", "se connecter", "connexion", "s'identifier", "iniciar sesión", "ingresar", "acceder", "entrar", "iniciar sessão", "fazer login",
	"acessar", "accedi", "entra", "inloggen", "aanmelden", "zaloguj", "zaloguj się", "giriş", "giriş yap", "oturum aç", "войти", "вход", "увійти", "вхід",
	"autentificare", "conectare", "conectează-te", "přihlásit", "přihlásit se", "prihlásiť sa", "logga in", "log ind", "logg inn", "kirjaudu", "kirjaudu sisään",
	"bejelentkezés", "belépés", "σύνδεση", "είσοδος", "تسجيل الدخول", "دخول", "لاگ ان", "لاگ ان کریں", "سائن ان", "سائن ان کریں", "ورود", "लॉग इन", "लॉग इन करें",
	"साइन इन", "साइन इन करें", "লগ ইন", "লগ ইন করুন", "সাইন ইন", "登录", "登入", "登錄", "ログイン", "サインイン", "로그인", "masuk", "log masuk", "đăng nhập", "เข้าสู่ระบบ",
	"התחברות", "התחבר", "כניסה",
}

// goOnWords stand on the button of a sign-in that asks for one thing at a time.
var goOnWords = []string{
	"weiter", "continuer", "suivant", "valider", "continuar", "siguiente", "avançar", "próximo", "continua", "avanti", "doorgaan", "volgende", "dalej", "kontynuuj",
	"devam", "devam et", "ileri", "продолжить", "далее", "продовжити", "далі", "continuă", "următorul", "pokračovat", "další", "pokračovať", "ďalej", "fortsätt",
	"nästa", "fortsæt", "næste", "fortsett", "neste", "jatka", "seuraava", "tovább", "folytatás", "συνέχεια", "επόμενο", "متابعة", "التالي", "جاری رکھیں", "ادامه",
	"जारी रखें", "आगे", "আগে", "继续", "繼續", "下一步", "次へ", "続ける", "계속", "다음", "lanjutkan", "berikutnya", "teruskan", "tiếp tục", "tiếp theo", "ดำเนินการต่อ", "ถัดไป", "המשך",
}

var (
	enterWords  = words{pattern(`^((sign|log) ?in( now| here| to (your|my) account)?|i (already )?have an account|already have an account.*|sign ?in with (email|password)|continue with email)$`), true, signInWords}
	submitWords = words{pattern(`^((sign|log) ?in( now| here| to (your|my) account)?|continue|next|submit|enter|go|let'?s go|start|sign ?in with (email|password)|continue with email)$`), true, slices.Concat(signInWords, goOnWords)}

	passwordWords = words{pattern(`pass(word|code)?\b|\bpin\b`), false, []string{"passwor", "kennwort", "mot de passe", "contraseña", "clave", "senha", "wachtwoord", "hasło", "şifre-", "parol-",
		"пароль", "heslo", "lösenord", "adgangskode", "passord", "salasana", "jelszó", "κωδικός", "كلمة المرور", "كلمة السر", "پاس ورڈ", "رمز عبور", "पासवर्ड", "পাসওয়ার্ড", "密码", "密碼",
		"パスワード", "비밀번호", "kata sandi", "kata laluan", "mật khẩu", "รหัสผ่าน", "סיסמה", "סיסמא"}}
	userWords = words{pattern(`user|e-?mail|login|phone|mobile|account|employee|staff|\bid\b`), false, []string{"benutzer", "mitarbeiter", "utilisateur", "identifiant", "usuario", "correo", "usuário",
		"utilizador", "utente", "gebruiker", "użytkownik", "kullanıcı", "e-posta", "почта", "пользовател", "логин", "користувач", "uživatel", "användar", "bruger", "bruker", "käyttäjä",
		"felhasználó", "χρήστη", "اسم المستخدم", "البريد", "صارف", "ای میل", "نام کاربری", "यूज़र", "उपयोगकर्ता", "ईमेल", "ইমেইল", "用户", "用戶", "邮箱", "郵箱", "手机号", "ユーザー", "メール", "아이디", "이메일",
		"pengguna", "tên đăng nhập", "ผู้ใช้", "อีเมล", "משתמש", "אימייל"}}
	searchWords = words{pattern(`search|filter|find|look up`), false, []string{"suche-", "recherch", "buscar", "cerca", "zoeken", "szukaj", "ara", "поиск-", "пошук-", "hledat", "sök", "بحث", "تلاش", "खोज", "搜索", "搜尋", "検索", "검색", "cari", "tìm", "ค้นหา", "חיפוש"}}
	wrongWords  = words{pattern(`incorrect|invalid|wrong|not match|doesn'?t match|no account|not found|failed|error|locked|too many|try again|required|expired|denied`), false, []string{
		"falsch", "ungültig", "fehler", "gesperrt", "invalide", "erreur", "erroné", "incorrecto", "inválid", "no válid", "errat-", "errore", "non valid", "incorret", "erro", "onjuist", "ongeldig",
		"nieprawidłow", "błąd", "błędn-", "hatalı", "yanlış", "geçersiz", "неверн", "неправильн", "ошибка", "помилка", "невірн", "greșit", "nesprávn", "chybn-", "felaktig", "fel", "forkert", "feil", "väärä",
		"virhe", "helytelen", "hibás", "λάθος", "خطأ", "غير صحيح", "غلط", "نادرست", "गलत", "अमान्य", "ভুল", "错误", "錯誤", "不正确", "不正確", "無效", "正しくありません", "間違", "エラー", "잘못", "올바르지", "salah", "tidak valid",
		"sai", "không đúng", "không hợp lệ", "ไม่ถูกต้อง", "שגוי", "שגיאה"}}

	// What is on the way to a sign-in: notices about cookies, and introductions.
	cookieWords = words{pattern(`\bcookies?\b|\bconsent\b|we value your privacy`), false, []string{"cookie", "çerez", "ciasteczk", "куки", "ملفات تعريف", "کوکیز", "कुकी", "クッキー", "쿠키", "privatsphäre"}}
	noThanks    = words{pattern(`^(reject|decline|refuse|deny)( all)?( cookies)?$|^(use |accept |allow )?(only )?(strictly )?(necessary|essential|required)( cookies)?( only)?$|^continue without accepting$|^no,? thanks$`), true, []string{
		"ablehnen", "alle ablehnen", "nur notwendige", "nur notwendige cookies", "nur erforderliche", "nur essenzielle", "tout refuser", "refuser", "refuser tout", "continuer sans accepter", "rechazar", "rechazar todo", "rechazar todas",
		"solo necesarias", "rejeitar", "rejeitar tudo", "recusar", "recusar todos", "rifiuta", "rifiuta tutto", "rifiuta tutti", "solo necessari", "weigeren", "alles weigeren", "alleen noodzakelijke", "odrzuć", "odrzuć wszystkie",
		"tylko niezbędne", "reddet", "tümünü reddet", "отклонить", "отклонить все", "только необходимые", "відхилити", "відхилити все", "respinge", "respinge tot", "odmítnout", "odmítnout vše", "avvisa", "avvisa alla", "afvis", "afvis alle",
		"avvis", "avvis alle", "hylkää", "vain välttämättömät", "elutasítom", "απόρριψη", "απόρριψη όλων", "رفض", "رفض الكل", "مسترد کریں", "अस्वीकार करें", "拒绝", "全部拒绝", "拒絕", "拒否", "すべて拒否", "거부", "모두 거부", "tolak", "tolak semua", "từ chối", "ปฏิเสธ", "דחה הכל"}}
	allRight = words{pattern(`^(i )?(accept|agree|allow|understand|consent)( (to )?all)?( cookies)?( and (continue|close|proceed))?$|^(got it|ok(ay)?|yes,? i agree|that'?s ok|close)[!.]?$`), true, []string{
		"akzeptieren", "alle akzeptieren", "alles akzeptieren", "zustimmen", "alle zulassen", "einverstanden", "verstanden", "accepter", "tout accepter", "accepter tout", "j'accepte", "d'accord", "aceptar", "aceptar todo", "aceptar todas",
		"acepto", "entendido", "aceitar", "aceitar tudo", "aceitar todos", "concordo", "accetta", "accetta tutto", "accetta tutti", "accetto", "ho capito", "accepteren", "alles accepteren", "akkoord", "akceptuj", "akceptuję", "zaakceptuj wszystkie",
		"akceptuj wszystkie", "zgadzam się", "rozumiem", "kabul et", "tümünü kabul et", "anladım", "принять", "принять все", "согласен", "понятно", "прийняти", "прийняти все", "accept toate", "de acord", "přijmout", "přijmout vše", "souhlasím",
		"prijať všetko", "godkänn", "godkänn alla", "acceptera alla", "accepter alle", "tillad alle", "godta", "godta alle", "hyväksy", "hyväksy kaikki", "elfogadom", "összes elfogadása", "αποδοχή", "αποδοχή όλων", "قبول", "قبول الكل", "موافق",
		"قبول کریں", "منظور", "پذیرش", "स्वीकार करें", "स्वीकार", "接受", "全部接受", "同意", "接受全部", "同意する", "すべて同意", "すべて許可", "동의", "모두 동의", "모두 허용", "terima", "terima semua", "setuju", "đồng ý", "chấp nhận", "ยอมรับ", "ยอมรับทั้งหมด", "אישור", "אשר הכל"}}
	skipWords = words{pattern(`^(skip( (intro|tour|tutorial|introduction|this|for now))?|get started|let'?s (go|start|begin)|start now|maybe later|not now)[!.]?$`), true, []string{
		"überspringen", "los geht's", "loslegen", "jetzt starten", "passer", "ignorer", "commencer", "c'est parti", "omitir", "saltar", "empezar", "comenzar", "pular", "começar", "salta", "inizia", "overslaan", "aan de slag", "pomiń", "zaczynamy",
		"rozpocznij", "atla", "geç", "başla", "пропустить", "начать", "пропустити", "почати", "omite", "începe", "přeskočit", "začít", "preskočiť", "hoppa över", "kom igång", "spring over", "kom i gang", "hopp over", "ohita", "aloita", "kihagyás",
		"kezdés", "παράλειψη", "ξεκινήστε", "تخطي", "ابدأ", "ابدأ الآن", "چھوڑیں", "شروع کریں", "رد کردن", "شروع", "छोड़ें", "शुरू करें", "এড়িয়ে যান", "শুরু করুন", "跳过", "跳過", "开始", "开始使用", "開始使用", "スキップ", "始める", "はじめる", "건너뛰기", "시작하기",
		"lewati", "mulai", "langkau", "bỏ qua", "bắt đầu", "ข้าม", "เริ่มต้น", "เริ่มต้นใช้งาน", "דלג", "התחל"}}
	nextWords = words{pattern(`^(next|continue)$`), true, goOnWords}
	// codeWords are on a screen that wants a code from a message or another app.
	codeWords = words{pattern(`(verification|security|one[- ]time|confirmation|authentication|authenticator|sms|login|access|\d[- ]digit|enter( the| your)?) (pass)?code|\botp\b|two[- ](factor|step)|\b2fa\b|authenticator app|code (we )?(sent|from)`), false, []string{
		"bestätigungscode", "sicherheitscode", "einmalcode", "stelligen code", "code de vérification", "code de sécurité", "código de verificación", "código de seguridad", "código de verificação", "código de segurança", "codice di verifica",
		"codice di sicurezza", "verificatiecode", "beveiligingscode", "kod weryfikacyjny", "kod sms", "doğrulama kodu", "код подтверждения", "код из смс", "код підтвердження", "cod de verificare", "ověřovací kód", "overovací kód", "verifieringskod",
		"bekræftelseskode", "bekreftelseskode", "vahvistuskoodi", "ellenőrző kód", "κωδικός επαλήθευσης", "رمز التحقق", "رمز التأكيد", "تصدیقی کوڈ", "کد تأیید", "सत्यापन कोड", "যাচাইকরণ কোড", "验证码", "驗證碼", "認証コード", "確認コード", "인증 코드", "인증번호",
		"kode verifikasi", "kod pengesahan", "mã xác minh", "mã xác nhận", "mã otp", "รหัสยืนยัน", "קוד אימות"}}
	loadingWords = words{pattern(`^(loading|please wait|just a (moment|second)|one moment|connecting|starting|initiali[sz]ing|checking|verifying)\b.{0,40}$`), false, []string{
		"wird geladen", "lädt", "bitte warten", "chargement", "veuillez patienter", "cargando", "espere por favor", "carregando", "aguarde", "caricamento", "attendere", "bezig met laden", "ładowanie", "proszę czekać", "yükleniyor", "lütfen bekleyin",
		"загрузка", "подождите", "завантаження", "зачекайте", "se încarcă", "načítání", "načítava", "laddar", "indlæser", "laster", "ladataan", "betöltés", "φόρτωση", "جاري التحميل", "جار التحميل", "لوڈ ہو رہا", "در حال بارگذاری", "लोड हो रहा", "লোড হচ্ছে",
		"加载中", "正在加载", "載入中", "読み込み中", "로딩", "불러오는 중", "memuat", "đang tải", "กำลังโหลด", "טוען"}}

	// carefulWords stand on buttons that a walk through an app stays away from:
	// what they do can't be taken back, or reaches other people. Rather one too
	// many here, since the walk only leaves that button out.
	carefulWords = words{pattern(`\b(sign ?out|log ?out|log ?off|sign ?up|register|delete|remove|erase|reset|clear|deactivate|unsubscribe|cancel|pay|buy|order|purchase|checkout|subscribe|upgrade|donate|submit|send|post|publish|share|invite|call|dial|sms|email|approve|reject|decline|accept|confirm|book|apply|save|upload|sos|panic|alarm|emergency|report|clock|check ?in|check ?out|start|stop|end|call off|download|google|apple|facebook|install)\b`), false, []string{
		// German
		"abmelden", "ausloggen", "registrier", "löschen", "löschung", "entfern", "zurücksetz", "deaktivier", "kündig", "abbrech", "storn-", "bezahl", "zahlen", "kaufen", "bestell", "abonn", "spenden", "senden", "absenden", "veröffentlich", "teilen", "einladen", "anrufen", "genehmig", "ablehn", "annehm", "akzeptier", "bestätig", "buchen", "speicher", "hochlad", "notruf", "notfall", "melden", "einstempel", "ausstempel", "beginnen", "starten", "beenden",
		// French
		"déconn", "s'inscrire", "supprim", "effacer", "réinitialis", "désactiv", "annuler", "payer", "achet", "commander", "envoyer", "publier", "partager", "inviter", "appeler", "approuv", "refuser", "accepter", "confirmer", "réserver", "enregistr", "téléverser", "urgence", "alerte", "signaler", "pointer", "démarrer", "commencer", "arrêter", "terminer",
		// Spanish and Portuguese
		"cerrar sesión", "salir", "sair", "registr", "elimin", "borrar", "apagar", "excluir", "remover", "restablec", "desactiv", "desativ", "cancel", "pagar", "comprar", "pedir", "enviar", "publicar", "compartir", "compartilh", "invitar", "convidar", "llamar", "ligar", "aprobar", "aprovar", "rechazar", "rejeitar", "recusar", "aceptar", "aceitar", "confirm", "reservar", "guardar", "salvar", "subir", "emerg", "alarma", "report", "fichar", "iniciar turno", "empezar", "comenzar", "começar", "detener", "parar", "finaliz", "terminar",
		// Italian, Romanian
		"esci", "disconnett", "iscriv", "cancell", "rimuov", "disattiv", "annull", "acquist", "ordina", "invia-", "pubblic", "condivid", "invita", "chiama", "approva", "rifiuta", "accett", "conferm", "prenota", "salva-", "carica", "allarme", "segnala", "timbra", "inizia", "avvia", "ferma", "deconect", "șterge", "anuleaz", "plăt-", "trimite", "salveaz", "respinge", "acceptă",
		// Dutch, Swedish, Danish, Norwegian, Finnish
		"uitloggen", "afmelden", "verwijder", "annuleer", "betal-", "kopen", "bestel", "versturen", "verzenden", "delen", "uitnodig", "bellen", "goedkeur", "afwijz", "weiger", "bevestig", "boeken", "opslaan", "nood-", "inklok", "uitklok", "beëindig", "stoppen", "logga ut", "radera", "ta bort", "avbryt", "betala", "köp", "skicka", "dela", "bjud in", "ring", "godkänn", "avvisa", "bekräfta", "boka", "spara", "avsluta", "log ud", "logg ut", "slet", "slett", "fjern", "annuller", "betaling", "køb", "kjøp", "send", "inviter", "godkend", "godkjenn", "afvis", "avvis", "bekræft", "bekreft", "gem", "lagre", "kirjaudu ulos", "poista", "peruuta", "maksa", "osta", "lähetä", "jaa", "hyväksy", "hylkää", "vahvista", "tallenna", "lopeta", "aloita",
		// Polish, Czech, Slovak, Hungarian, Turkish, Greek
		"wyloguj", "usuń", "zarejestruj", "anuluj", "zapłać", "kup", "zamów", "wyślij", "udostępnij", "zaproś", "zadzwoń", "zatwierdź", "odrzuć", "akceptuj", "potwierdź", "rezerwuj", "zapisz", "zgłoś", "rozpocznij", "zakończ", "odhlásit", "odhlásiť", "smazat", "odstranit", "odstrániť", "zrušit", "zrušiť", "zaplatit", "koupit", "odeslat", "odoslať", "sdílet", "schválit", "zamítnout", "potvrdit", "uložit", "uložiť", "ukončit", "začít", "kijelentkez", "törl-", "mégse", "fizet", "vásárl", "küld-", "megoszt", "jóváhagy", "elutasít", "elfogad", "mentés", "çıkış", "oturumu kapat", "sil", "kaldır", "iptal", "öde", "ödeme", "satın", "sipariş", "gönder", "paylaş", "davet", "onayla", "reddet", "kabul", "kaydet", "başlat", "bitir", "durdur", "αποσύνδεση", "διαγραφή", "ακύρωση", "πληρωμή", "αγορά", "αποστολή", "κοινοποίηση", "έγκριση", "απόρριψη", "αποδοχή", "επιβεβαίωση", "αποθήκευση", "έναρξη", "λήξη",
		// Russian, Ukrainian
		"выйти", "выход", "удал-", "очист-", "сброс-", "отмен-", "оплат-", "купить", "заказ-", "отправ", "опублик", "подел-", "приглас", "позвон", "одобр", "отклон", "принять", "подтверд", "заброн", "сохран", "загруз", "тревог", "начать", "заверш", "остановить", "вийти", "видал-", "скасув", "сплат-", "купити", "надісл", "поділ-", "схвал-", "відхил", "прийняти", "підтверд", "зберег", "почати",
		// Arabic, Urdu, Persian, Hebrew
		"خروج", "حذف", "إلغاء", "دفع", "شراء", "طلب", "إرسال", "نشر", "مشاركة", "دعوة", "اتصال", "موافق", "رفض", "قبول", "تأكيد", "حجز", "حفظ", "طوارئ", "إبلاغ", "بدء", "إنهاء", "لاگ آؤٹ", "منسوخ", "ادائیگی", "خرید", "بھیج", "شیئر", "کال", "منظور", "مسترد", "قبول", "تصدیق", "محفوظ", "شروع", "ختم", "لغو", "پرداخت", "ارسال", "تأیید", "ذخیره", "התנתק", "מחק", "מחיקה", "ביטול", "תשלום", "קנה", "שלח", "שתף", "הזמן", "אשר", "דחה", "שמור", "התחל", "סיים",
		// Hindi, Bengali
		"लॉग आउट", "साइन आउट", "हटाएं", "मिटाएं", "रद्द", "भुगतान", "खरीद", "भेज", "साझा", "शेयर", "कॉल", "स्वीकार", "अस्वीकार", "पुष्टि", "सहेज", "शुरू", "समाप्त", "লগ আউট", "মুছ", "বাতিল", "পাঠ", "শেয়ার", "অনুমোদন", "নিশ্চিত", "সংরক্ষণ", "শুরু", "শেষ",
		// Chinese, Japanese, Korean
		"退出", "登出", "注销", "註銷", "删除", "刪除", "清除", "清空", "取消", "支付", "付款", "购买", "購買", "下单", "提交", "发送", "發送", "发布", "發布", "分享", "邀请", "邀請", "呼叫", "拨打", "批准", "拒绝", "拒絕", "接受", "确认", "確認", "预订", "預訂", "保存", "儲存", "上传", "上傳", "紧急", "緊急", "报警", "打卡", "开始", "開始", "结束", "結束", "停止",
		"ログアウト", "サインアウト", "削除", "消去", "リセット", "キャンセル", "支払", "購入", "注文", "送信", "投稿", "公開", "共有", "招待", "電話", "承認", "拒否", "却下", "承諾", "予約", "出勤", "退勤", "終了", "報告", "로그아웃", "삭제", "제거", "초기화", "취소", "결제", "구매", "주문", "보내기", "전송", "게시", "공유", "초대", "전화", "승인", "거절", "거부", "수락", "확인", "예약", "저장", "긴급", "신고", "출근", "퇴근", "시작", "종료", "중지",
		// Indonesian, Malay, Vietnamese, Thai
		"keluar", "hapus", "padam", "batal", "bayar", "beli", "pesan", "kirim", "hantar", "bagikan", "kongsi", "undang", "jemput", "panggil", "setuju", "tolak", "terima", "konfirmasi", "sahkan", "simpan", "unggah", "darurat", "lapor", "mulai", "mula", "selesai", "tamat", "đăng xuất", "xóa", "xoá", "hủy", "huỷ", "thanh toán", "mua", "đặt", "gửi", "chia sẻ", "mời", "gọi", "duyệt", "từ chối", "chấp nhận", "xác nhận", "lưu", "khẩn cấp", "bắt đầu", "kết thúc", "ออกจากระบบ", "ลบ", "ยกเลิก", "ชำระ", "ซื้อ", "สั่งซื้อ", "ส่ง", "แชร์", "เชิญ", "โทร", "อนุมัติ", "ปฏิเสธ", "ยอมรับ", "ยืนยัน", "จอง", "บันทึก", "ฉุกเฉิน", "เริ่ม", "สิ้นสุด",
	}}
)
