import { base64ToBytes } from '../crypto/base64'

/** A whole public key as hex, for comparing it with somebody in person. */
export function fullFingerprint(publicKeyBase64: string): string {
  try {
    const hex = Array.from(base64ToBytes(publicKeyBase64), (b) =>
      b.toString(16).padStart(2, '0'),
    ).join('')
    return hex.match(/.{1,4}/g)?.join(' ') ?? '?'
  } catch {
    return '?'
  }
}

/** A short, readable form of a public key, e.g. "3b6a-27bc-ceb6". Names are not
 * unique, so this is what tells two people with the same name apart. */
export function fingerprint(publicKeyBase64: string): string {
  return fullFingerprint(publicKeyBase64).split(' ').slice(0, 3).join('-')
}
