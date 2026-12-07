/* What the shell's account controls show, read once for the desktop top bar
 * and the phone's top bar and sheets: who is signed in, the current project,
 * the balance, the language and theme, and the unread updates. */
import { useTranslation } from 'react-i18next';
import {
  LANGUAGE_OPTIONS,
  normalizeLanguage,
} from './headerbar/ChromeControls';
import { useConsoleScope } from '../../context/ConsoleScope';
import { useActualTheme, useSetTheme } from '../../context/Theme';
import { useSession } from '../../context/User';
import { useProject } from '../../features/projects/ProjectContext';
import { asMicroUSD, microUSDToUSD } from '../../helpers/money';
import { useAnnouncementsUnread } from '../../hooks/common/useAnnouncementsUnread';
import { useSelfQuery } from '../../hooks/common/useSelfQuery';
import { useSidebar } from '../../hooks/common/useSidebar';

export function useShellAccount() {
  const { i18n } = useTranslation();
  const user = useSession().user;
  const project = useProject();
  const { activeScope } = useConsoleScope();
  const { isModuleVisible } = useSidebar();
  const self = useSelfQuery(Boolean(user));
  const { hasUnread } = useAnnouncementsUnread(Boolean(user));
  const actualTheme = useActualTheme();
  const rawSetTheme = useSetTheme();
  const setTheme =
    typeof rawSetTheme === 'function' ? rawSetTheme : () => undefined;

  const viewerName =
    project.viewerName ||
    (typeof user?.display_name === 'string' && user.display_name) ||
    user?.username ||
    '';
  const email = typeof user?.email === 'string' ? user.email : '';
  /* The trigger names where the reader is standing: the project when the
     deployment has projects, otherwise the account itself. */
  const placeName =
    project.enabled && project.current ? project.currentName : viewerName;
  const projectShared = project.enabled && Boolean(project.current?.isShared);
  /* An API-key pass has no wallet, a deployment can switch the page off, and
     a project member spends a budget, not a balance of their own. */
  const showWallet =
    activeScope.kind !== 'key_pass' && isModuleVisible('account', 'wallet');
  const balanceMicro = projectShared
    ? project.isManager
      ? project.current?.balanceMicro
      : null
    : (self.data?.quota as number | undefined);
  const balance =
    showWallet && balanceMicro !== null && balanceMicro !== undefined
      ? '$' +
        microUSDToUSD(asMicroUSD(balanceMicro)).toLocaleString('en-US', {
          maximumFractionDigits: 2,
          minimumFractionDigits: 2,
        })
      : null;

  const language = normalizeLanguage(i18n.language);
  const activeLanguage =
    LANGUAGE_OPTIONS.find((option) => option.value === language) ??
    LANGUAGE_OPTIONS[0];
  const changeLanguage = (next: string) => {
    localStorage.setItem('i18nextLng', next);
    void i18n.changeLanguage(next);
  };
  const isDark = actualTheme === 'dark';

  return {
    activeLanguage,
    balance,
    // Nothing to switch to with one project (brand/console.md §1).
    canSwitchProject:
      project.enabled &&
      Boolean(project.current) &&
      project.projects.length > 1,
    changeLanguage,
    email,
    hasUnread,
    initial: (viewerName.trim()[0] || '?').toUpperCase(),
    isDark,
    placeName: placeName || viewerName,
    setTheme,
    showWallet,
    viewerName,
  };
}
