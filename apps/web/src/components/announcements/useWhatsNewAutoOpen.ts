/* A critical announcement opens the updates panel by itself, at most once a
 * day per account on this browser. Everything else only lights the unread dot
 * on the account trigger. The shell calls this once on every console page. */
import { useEffect } from 'react';
import {
  markAutoOpenedToday,
  readLastAutoOpenDay,
  shouldAutoOpenToday,
  todayDayKey,
} from './whatsNewAutoOpen';
import { openWhatsNewDialog } from './whatsNewChannel';
import { useSession } from '../../context/User';
import { useAnnouncementsUnread } from '../../hooks/common/useAnnouncementsUnread';

export function useWhatsNewAutoOpen() {
  const user = useSession().user;
  const { criticalAnnouncement, hasCritical } = useAnnouncementsUnread(
    Boolean(user),
  );

  useEffect(() => {
    if (!user || !hasCritical) return;
    const userKey = String(user.id ?? user.username ?? 'anon');
    if (!shouldAutoOpenToday(readLastAutoOpenDay(userKey), todayDayKey(), true))
      return;
    markAutoOpenedToday(userKey);
    openWhatsNewDialog({ pinnedAnnouncement: criticalAnnouncement });
  }, [criticalAnnouncement, hasCritical, user]);
}
