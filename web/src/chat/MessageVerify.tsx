import { useState } from 'react'
import { ApiRequestError, fetchProof, verifyMessage } from '../api/client'
import { useTranslation } from '../i18n/LanguageContext'

interface Props {
  chatId: string
  sequence: number
}

type VerifyStatus =
  | { kind: 'idle' }
  | { kind: 'checking' }
  | { kind: 'done'; valid: boolean; reason?: string }
  | { kind: 'error'; message: string }

type ProofStatus =
  | { kind: 'idle' }
  | { kind: 'checking' }
  | { kind: 'done'; merkleRoot: string; steps: number }
  | { kind: 'not-sealed' }
  | { kind: 'error'; message: string }

/** Per-message controls: verify signature/hash-chain in isolation, and fetch
 * its Merkle inclusion proof once the covering snapshot has sealed. */
export function MessageVerify({ chatId, sequence }: Props) {
  const [verify, setVerify] = useState<VerifyStatus>({ kind: 'idle' })
  const [proof, setProof] = useState<ProofStatus>({ kind: 'idle' })
  const { t } = useTranslation()

  const runVerify = async () => {
    setVerify({ kind: 'checking' })
    try {
      const result = await verifyMessage(chatId, sequence)
      setVerify({ kind: 'done', valid: result.valid, reason: result.reason })
    } catch (err) {
      setVerify({ kind: 'error', message: err instanceof Error ? err.message : String(err) })
    }
  }

  const runProof = async () => {
    setProof({ kind: 'checking' })
    try {
      const result = await fetchProof(chatId, sequence)
      setProof({ kind: 'done', merkleRoot: result.merkle_root, steps: result.proof.length })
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
      <button
        type="button"
        onClick={() => void runVerify()}
        disabled={verify.kind === 'checking'}
        title={t('verify.verifyTitle')}
      >
        {t('verify.verify')}
      </button>
      {verify.kind === 'done' && (
        <span className={verify.valid ? 'verify-valid' : 'verify-invalid'}>
          {verify.valid
            ? t('verify.valid')
            : t('verify.invalid', { reason: verify.reason ?? t('verify.unknownReason') })}
        </span>
      )}
      {verify.kind === 'error' && <span className="verify-invalid">{verify.message}</span>}

      <button
        type="button"
        onClick={() => void runProof()}
        disabled={proof.kind === 'checking'}
        title={t('verify.proofTitle')}
      >
        {t('verify.proof')}
      </button>
      {proof.kind === 'done' && (
        <span className="verify-valid">
          {t('verify.proofResult', { root: proof.merkleRoot.slice(0, 8), steps: proof.steps })}
        </span>
      )}
      {proof.kind === 'not-sealed' && <span>{t('verify.notSealed')}</span>}
      {proof.kind === 'error' && <span className="verify-invalid">{proof.message}</span>}
    </span>
  )
}
