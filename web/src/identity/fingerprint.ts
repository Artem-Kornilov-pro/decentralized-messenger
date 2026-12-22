import { base64ToBytes } from '../crypto/base64'

/** A short, readable form of a public key, e.g. "3b6a-27bc-ceb6". Names are not
 * unique, so this is what tells two people with the same name apart. */
export function fingerprint(publicKeyBase64: string): string {
  try {
    const hex = Array.from(base64ToBytes(publicKeyBase64).slice(0, 6), (b) =>
      b.toString(16).padStart(2, '0'),
    ).join('')
    return hex.match(/.{4}/g)?.join('-') ?? '?'
  } catch {
    return '?'
  }
}
