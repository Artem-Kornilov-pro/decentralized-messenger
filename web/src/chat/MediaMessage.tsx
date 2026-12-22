import { useEffect, useState } from 'react'
import { base64ToBytes } from '../crypto/base64'
import { decrypt } from '../crypto/aesgcm'
import type { LogEntry } from '../api/types'
import { useTranslation } from '../i18n/LanguageContext'

interface Props {
  entry: LogEntry
  contentKey: Uint8Array | null
}

/** Outcome of decrypting with one particular key; url is null if it failed. */
interface Decrypted {
  key: Uint8Array
  url: string | null
}

/** Decrypts and renders a photo/video message. Each entry gets its own
 * object URL, revoked on cleanup so decrypted media doesn't pile up in
 * memory as the chat grows. */
export function MediaMessage({ entry, contentKey }: Props) {
  const [decrypted, setDecrypted] = useState<Decrypted | null>(null)
  const { t } = useTranslation()

  useEffect(() => {
    if (!contentKey) return
    let url: string | null = null
    let cancelled = false

    void decrypt(contentKey, base64ToBytes(entry.message.content))
      .then((plaintext) => {
        if (cancelled) return
        // Same Uint8Array<ArrayBufferLike> vs ArrayBuffer-only BlobPart
        // typing friction as crypto/aesgcm.ts's asBufferSource — not a real
        // runtime concern, plaintext is always a plain ArrayBuffer view.
        url = URL.createObjectURL(
          new Blob([plaintext as BlobPart], { type: entry.message.content_type }),
        )
        setDecrypted({ key: contentKey, url })
      })
      .catch(() => {
        if (!cancelled) setDecrypted({ key: contentKey, url: null })
      })

    return () => {
      cancelled = true
      if (url) URL.revokeObjectURL(url)
    }
  }, [entry.message.content, entry.message.content_type, contentKey])

  if (!contentKey) {
    return <span className="media-placeholder">{t('media.noKey')}</span>
  }
  if (decrypted?.key !== contentKey) {
    return <span className="media-placeholder">{t('media.loading')}</span>
  }
  if (!decrypted.url) {
    return <span className="media-placeholder">{t('media.error')}</span>
  }

  if (entry.message.content_type.startsWith('video/')) {
    return <video src={decrypted.url} controls className="media-content" />
  }
  return <img src={decrypted.url} alt={entry.message.filename ?? ''} className="media-content" />
}
