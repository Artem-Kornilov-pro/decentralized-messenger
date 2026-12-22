import { useEffect, useState } from 'react'
import { ApiRequestError, fetchProof } from '../api/client'
import type { LogEntry } from '../api/types'
import { verifyEntry, verifyMerkleProof, type VerifyFailure } from '../crypto/verify'
import { useTranslation } from '../i18n/LanguageContext'

interface Props {
  chatId: string
  entry: LogEntry
  /** Hash of the entry before this one, or null if it is not loaded. */
  prevHash: string | null
  /** Hash of the entry its author had seen, or null if it is not loaded. */
  seenHash: string | null
}

type VerifyStatus = { kind: 'checking' } | { kind: 'done'; failure: VerifyFailure | null }

type ProofStatus =
  | { kind: 'idle' | 'checking' | 'invalid' | 'not-sealed' }
  | { kind: 'valid'; merkleRoot: string; steps: number }
  | { kind: 'error'; message: string }

/** Checks a message in the browser as soon as it is shown, and on request its
 * Merkle inclusion proof once the covering snapshot has sealed. */
export function MessageVerify({ chatId, entry, prevHash, seenHash }: Props) {
  const [verify, setVerify] = useState<VerifyStatus>({ kind: 'checking' })
  const [proof, setProof] = useState<ProofStatus>({ kind: 'idle' })
  const { t } = useTranslation()

  useEffect(() => {
    let cancelled = false
    void verifyEntry(chatId, entry, prevHash, seenHash).then((failure) => {
      if (!cancelled) setVerify({ kind: 'done', failure })
    })
    return () => {
      cancelled = true
    }
  }, [chatId, entry, prevHash, seenHash])

  const checkProof = async () => {
    setProof({ kind: 'checking' })
    try {
      const result = await fetchProof(chatId, entry.sequence)
      const valid =
        result.entry_hash === entry.entry_hash &&
        (await verifyMerkleProof(entry.entry_hash, result.proof, result.merkle_root))
      setProof(
        valid
          ? { kind: 'valid', merkleRoot: result.merkle_root, steps: result.proof.length }
          : { kind: 'invalid' },
      )
    } catch (err) {
      if (err instanceof ApiRequestError && err.status === 409) {
        setProof({ kind: 'not-sealed' })
      } else {
        setProof({ kind: 'error', message: err instanceof Error ? err.message : String(err) })
      }
    }
  }

  return (
    <span className="message-verify">
      {verify.kind === 'checking' && <span>{t('verify.checking')}</span>}
      {verify.kind === 'done' &&
        (verify.failure === null ? (
          <span className="verify-valid" title={t('verify.validTitle')}>
            ✓ {t('verify.valid')}
          </span>
        ) : (
          <strong className="verify-invalid" role="alert">
            ✗ {t(`verify.failure.${verify.failure}`)}
          </strong>
        ))}

      <button
        type="button"
        className="link-button"
        onClick={() => void checkProof()}
        disabled={proof.kind === 'checking'}
        title={t('verify.proofTitle')}
      >
        {t('verify.proof')}
      </button>
      {proof.kind === 'valid' && (
        <span className="verify-valid">
          {t('verify.proofResult', { root: proof.merkleRoot.slice(0, 8), steps: proof.steps })}
        </span>
      )}
      {proof.kind === 'invalid' && <span className="verify-invalid">{t('verify.proofInvalid')}</span>}
      {proof.kind === 'not-sealed' && <span>{t('verify.notSealed')}</span>}
      {proof.kind === 'error' && <span className="verify-invalid">{proof.message}</span>}
    </span>
  )
}
