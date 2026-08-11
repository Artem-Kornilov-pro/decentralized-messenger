export const en = {
  'app.subtitle': 'Cryptographically verified messages — no account, no server-side trust required.',
  'app.resetIdentity': 'Reset identity',

  'identity.description':
    'Pick a display name. It generates an Ed25519 key pair and stores it only in this browser — the private key never leaves your device.',
  'identity.hint':
    "This is just a nickname, not a login: there's no password and no registration. Anyone can pick the same name — a message's authenticity comes from its cryptographic signature, not the name.",
  'identity.placeholder': 'Display name',
  'identity.submit': 'Create identity',
  'identity.submitBusy': 'Creating…',

  'chatList.title': 'Chats',
  'chatList.joinPlaceholder': 'Chat ID — agree on one with the other side',
  'chatList.join': 'Join',
  'chatList.hint': 'A chat is created automatically by its first message. Pick any ID and share it with whoever you want to talk to.',
  'chatList.empty': 'No chats yet — join one above.',
  'chatList.leaveTitle': 'Remove from this list (does not delete the chat)',
  'chatList.selectPrompt': 'Select a chat on the left, or join a new one.',

  'chatView.statusLive': 'Live',
  'chatView.statusLoading': 'Loading history…',
  'chatView.loadMore': 'Load more',
  'chatView.composerPlaceholder': 'Type a message',
  'chatView.send': 'Send',
  'chatView.attach': 'Attach',
  'chatView.attachTitleReady': 'Attach a photo or video',
  'chatView.attachTitleNoKey': 'Set an encryption key first (see panel above)',
  'chatView.unreadable': '(unreadable)',

  'contentKey.title': 'Encryption key for photos & videos',
  'contentKey.copy': 'Copy',
  'contentKey.copied': 'Copied',
  'contentKey.label': 'encryption key',
  'contentKey.missing': "No encryption key set for this chat yet — photos and videos can't be sent or viewed until one is.",
  'contentKey.explain':
    'This key encrypts photos and videos so only people in this chat can view them — the server never sees it. Generate one and share it with the other side out of band (chat app, in person, etc.), or paste in a key they sent you.',
  'contentKey.pastePlaceholder': 'Paste a key from another participant',
  'contentKey.use': 'Use',
  'contentKey.generate': 'Generate new key',

  'verify.verify': 'Verify',
  'verify.verifyTitle': "Check this message's signature and its link in the hash chain",
  'verify.valid': 'valid',
  'verify.invalid': 'invalid — {{reason}}',
  'verify.unknownReason': 'unknown reason',
  'verify.proof': 'Proof',
  'verify.proofTitle': 'Fetch a Merkle inclusion proof for this message',
  'verify.proofResult': 'root {{root}}… ({{steps}} steps)',
  'verify.notSealed': 'not covered by a snapshot yet',

  'chatVerify.button': 'Verify whole chat',
  'chatVerify.buttonTitle': 'Walk the entire hash chain and check every signature',
  'chatVerify.checking': 'Verifying…',
  'chatVerify.valid': 'valid — {{entries}} messages',
  'chatVerify.invalid': 'invalid — {{reason}}',

  'media.noKey': 'Encrypted media — set the encryption key above to view it',
  'media.error': "Couldn't decrypt this media",
  'media.loading': 'Decrypting…',

  'lang.switchTo': 'Switch to {{lang}}',
} as const

export type TranslationKey = keyof typeof en

export const ru: Record<TranslationKey, string> = {
  'app.subtitle': 'Криптографически проверяемые сообщения — без аккаунта и без доверия к серверу.',
  'app.resetIdentity': 'Сбросить личность',

  'identity.description':
    'Придумайте отображаемое имя. Будет создана пара ключей Ed25519, которая хранится только в этом браузере — приватный ключ никуда не отправляется.',
  'identity.hint':
    'Это просто ник, а не логин: без пароля и без регистрации. Одно и то же имя может выбрать кто угодно — подлинность сообщения подтверждает не имя, а криптографическая подпись.',
  'identity.placeholder': 'Отображаемое имя',
  'identity.submit': 'Создать личность',
  'identity.submitBusy': 'Создаём…',

  'chatList.title': 'Чаты',
  'chatList.joinPlaceholder': 'ID чата — договоритесь о нём с собеседником',
  'chatList.join': 'Войти',
  'chatList.hint': 'Чат создаётся автоматически первым сообщением. Придумайте любой ID и поделитесь им с тем, с кем хотите общаться.',
  'chatList.empty': 'Пока нет чатов — присоединитесь к одному выше.',
  'chatList.leaveTitle': 'Убрать из списка (сам чат не удаляется)',
  'chatList.selectPrompt': 'Выберите чат слева или присоединитесь к новому.',

  'chatView.statusLive': 'В реальном времени',
  'chatView.statusLoading': 'Загрузка истории…',
  'chatView.loadMore': 'Загрузить ещё',
  'chatView.composerPlaceholder': 'Введите сообщение',
  'chatView.send': 'Отправить',
  'chatView.attach': 'Прикрепить',
  'chatView.attachTitleReady': 'Прикрепить фото или видео',
  'chatView.attachTitleNoKey': 'Сначала задайте ключ шифрования (см. панель выше)',
  'chatView.unreadable': '(не удалось прочитать)',

  'contentKey.title': 'Ключ шифрования для фото и видео',
  'contentKey.copy': 'Копировать',
  'contentKey.copied': 'Скопировано',
  'contentKey.label': 'ключ шифрования',
  'contentKey.missing': 'Для этого чата ещё не задан ключ шифрования — фото и видео нельзя ни отправить, ни посмотреть, пока он не появится.',
  'contentKey.explain':
    'Этот ключ шифрует фото и видео, чтобы их видели только участники чата — сервер его не увидит. Сгенерируйте ключ и передайте собеседнику любым удобным способом (в другом мессенджере, лично и т.п.), либо вставьте ключ, полученный от него.',
  'contentKey.pastePlaceholder': 'Вставьте ключ, полученный от собеседника',
  'contentKey.use': 'Применить',
  'contentKey.generate': 'Сгенерировать новый ключ',

  'verify.verify': 'Проверить',
  'verify.verifyTitle': 'Проверить подпись сообщения и его связь в цепочке хешей',
  'verify.valid': 'подлинно',
  'verify.invalid': 'недействительно — {{reason}}',
  'verify.unknownReason': 'причина неизвестна',
  'verify.proof': 'Доказательство',
  'verify.proofTitle': 'Получить Merkle-доказательство включения для этого сообщения',
  'verify.proofResult': 'корень {{root}}… ({{steps}} шагов)',
  'verify.notSealed': 'ещё не покрыто снапшотом',

  'chatVerify.button': 'Проверить весь чат',
  'chatVerify.buttonTitle': 'Пройти по всей цепочке хешей и проверить каждую подпись',
  'chatVerify.checking': 'Проверяем…',
  'chatVerify.valid': 'подлинно — {{entries}} сообщений',
  'chatVerify.invalid': 'недействительно — {{reason}}',

  'media.noKey': 'Зашифрованное медиа — задайте ключ шифрования выше, чтобы посмотреть',
  'media.error': 'Не удалось расшифровать медиа',
  'media.loading': 'Расшифровка…',

  'lang.switchTo': 'Переключить на {{lang}}',
}

export type Lang = 'en' | 'ru'

export const translations: Record<Lang, Record<TranslationKey, string>> = { en, ru }
