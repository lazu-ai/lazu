/**
 * Copy plain text without pulling the UI/toast helper graph into consumers.
 *
 * The legacy execCommand fallback is intentionally retained for browsers and
 * embedded webviews where the async Clipboard API is unavailable.
 */
export async function copy(text: unknown): Promise<boolean> {
  const value = String(text);
  try {
    await navigator.clipboard.writeText(value);
    return true;
  } catch {
    let textarea: HTMLTextAreaElement | null = null;
    try {
      textarea = window.document.createElement('textarea');
      textarea.value = value;
      textarea.setAttribute('readonly', '');
      textarea.style.position = 'fixed';
      textarea.style.left = '-9999px';
      textarea.style.top = '-9999px';
      window.document.body.appendChild(textarea);
      textarea.select();
      // execCommand reports failure by returning false — most often because
      // the click that started this has already expired. Passing that on is
      // what lets callers avoid claiming a copy that never happened.
      return window.document.execCommand('copy');
    } catch (error: unknown) {
      console.error(error);
      return false;
    } finally {
      textarea?.remove();
    }
  }
}

/**
 * Copy a value that is still being fetched. iOS Safari drops the click's
 * permission across an `await`, so the clipboard write starts inside the
 * click with a Promise-backed ClipboardItem; browsers without one wait for
 * the value and copy it then.
 */
export async function copyLater(value: Promise<string>): Promise<boolean> {
  if (
    typeof ClipboardItem !== 'undefined' &&
    typeof navigator.clipboard?.write === 'function'
  ) {
    try {
      await navigator.clipboard.write([
        new ClipboardItem({
          'text/plain': value.then(
            (text) => new Blob([text], { type: 'text/plain' }),
          ),
        }),
      ]);
      return true;
    } catch {
      // Fall through: the value may still copy the ordinary way.
    }
  }
  return copy(await value);
}
