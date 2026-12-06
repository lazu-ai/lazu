// The open channel between the places that offer search (the top bar's
// search field, ⌘K, the phone's search button) and the command palette.
// It lives in its own module so a trigger can open the palette without
// importing it.

export const COMMAND_PALETTE_OPEN_EVENT = 'lazu:open-command-palette';

export const openCommandPalette = () => {
  window.dispatchEvent(new CustomEvent(COMMAND_PALETTE_OPEN_EVENT));
};

/** ⌘ on Apple platforms, Ctrl elsewhere. */
export const isApplePlatform = () =>
  typeof navigator !== 'undefined' &&
  /mac|iphone|ipad|ipod/i.test(
    (navigator as Navigator & { userAgentData?: { platform?: string } })
      .userAgentData?.platform || navigator.platform,
  );

/** A shortcut never fires while the reader is typing. */
export const isEditableTarget = (target: EventTarget | null) => {
  const element = target as HTMLElement | null;
  if (!element) return false;
  return (
    element.isContentEditable ||
    ['INPUT', 'TEXTAREA', 'SELECT'].includes(element.tagName)
  );
};
