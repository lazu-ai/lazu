/* Mounts the ⌘K palette on first use: ⌘K / Ctrl+K anywhere, or any search
 * trigger through openCommandPalette(). The palette's code loads then, so a
 * page that never opens it never downloads it. */
import { lazy, Suspense, useEffect, useState } from 'react';
import { COMMAND_PALETTE_OPEN_EVENT, isApplePlatform } from './commandChannel';

const CommandPalette = lazy(() => import('./CommandPalette'));

const CommandPaletteHost = () => {
  const [loaded, setLoaded] = useState(false);
  const [open, setOpen] = useState(false);

  useEffect(() => {
    const show = () => {
      setLoaded(true);
      setOpen(true);
    };
    const onKeyDown = (event: KeyboardEvent) => {
      const modifier = isApplePlatform() ? event.metaKey : event.ctrlKey;
      if (!modifier || event.altKey || event.shiftKey) return;
      if (event.key.toLowerCase() !== 'k') return;
      event.preventDefault();
      setLoaded(true);
      setOpen((previous) => !previous);
    };
    window.addEventListener(COMMAND_PALETTE_OPEN_EVENT, show);
    window.addEventListener('keydown', onKeyDown);
    return () => {
      window.removeEventListener(COMMAND_PALETTE_OPEN_EVENT, show);
      window.removeEventListener('keydown', onKeyDown);
    };
  }, []);

  return loaded ? (
    <Suspense fallback={null}>
      <CommandPalette onOpenChange={setOpen} open={open} />
    </Suspense>
  ) : null;
};

export default CommandPaletteHost;
