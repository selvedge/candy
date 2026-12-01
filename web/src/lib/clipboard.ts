/**
 * Copies text to the clipboard. navigator.clipboard needs a secure context,
 * and Candy is normally served over plain http on a lab network, so fall back
 * to a hidden textarea and document.execCommand('copy').
 */
export async function copyText(text: string): Promise<boolean> {
  if (window.isSecureContext && navigator.clipboard?.writeText) {
    try {
      await navigator.clipboard.writeText(text)
      return true
    } catch {
      // fall through to the legacy path
    }
  }
  const ta = document.createElement('textarea')
  ta.value = text
  ta.setAttribute('readonly', '')
  ta.style.position = 'fixed'
  ta.style.top = '0'
  ta.style.left = '-9999px'
  ta.style.opacity = '0'
  // Append inside an open dialog if there is one, otherwise its focus trap
  // would take the selection away before the copy.
  const host = document.querySelector('[role="dialog"]') ?? document.body
  host.appendChild(ta)
  const prev = document.activeElement as HTMLElement | null
  ta.focus()
  ta.select()
  ta.setSelectionRange(0, text.length)
  let ok = false
  try {
    ok = document.execCommand('copy')
  } catch {
    ok = false
  }
  ta.remove()
  prev?.focus?.()
  return ok
}
