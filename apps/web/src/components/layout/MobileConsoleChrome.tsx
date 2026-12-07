/* The console's chrome on a phone (brand/console.md §1, Shell 2). One top
 * bar: the account button (named after the project or the account), service
 * status while something is wrong, search, the balance and the menu. The
 * account button opens a bottom sheet; the menu covers the page under the
 * bar. Nothing slides in from a side and there is no bottom tab bar. */
import {
  ArrowUpRight,
  Bell,
  ChevronDown,
  CircleHelp,
  LogOut,
  Menu,
  Search,
  Settings,
  Wallet,
  X,
} from 'lucide-react';
import { Fragment, useEffect, useRef, useState, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { Link, useLocation } from 'react-router-dom';
import './console-topbar.css';
import { openCommandPalette } from './commandChannel';
import { LANGUAGE_OPTIONS } from './headerbar/ChromeControls';
import { openHelpSheet } from './HelpSheet';
import { isNavigationPathActive } from './routeMeta';
import { preloadConsoleRoute } from './routePreload';
import { useConsoleNav } from './useConsoleNav';
import { useShellAccount } from './useShellAccount';
import { useSignOut } from './useSignOut';
import { ProjectSwitcher } from '../../features/projects/components/ProjectSwitcher';
import { getDocsPageURL } from '../../helpers/brandUrls';
import { getLucideIcon } from '../../helpers/lucide';
import {
  localizedMarketingPath,
  type MarketingLocale,
} from '../../helpers/marketingLocale';
import { openWhatsNewDialog } from '../announcements/whatsNewChannel';
import { Modal } from '../ui/modal';
import { StatusCenter } from '../ui/status-center';

type SheetRowProps = {
  children: ReactNode;
  icon: ReactNode;
  meta?: ReactNode;
  onClick?: () => void;
  to?: string;
};

const SheetRow = ({ children, icon, meta, onClick, to }: SheetRowProps) => {
  const body = (
    <>
      {icon}
      <span className='shell-sheet__label'>{children}</span>
      {meta ? <span className='shell-sheet__meta'>{meta}</span> : null}
    </>
  );
  return to ? (
    <Link
      className='shell-sheet__row'
      onClick={onClick}
      onFocus={() => preloadConsoleRoute(to)}
      onPointerEnter={() => preloadConsoleRoute(to)}
      to={to}
    >
      {body}
    </Link>
  ) : (
    <button className='shell-sheet__row' onClick={onClick} type='button'>
      {body}
    </button>
  );
};

const MobileConsoleChrome = () => {
  const { t } = useTranslation();
  const location = useLocation();
  const account = useShellAccount();
  const { sections } = useConsoleNav();
  const { requestSignOut, signOutDialog } = useSignOut();
  const [sheet, setSheet] = useState<'account' | 'nav' | null>(null);
  const close = () => setSheet(null);
  const navRef = useRef<HTMLElement>(null);
  const triggerRef = useRef<HTMLButtonElement>(null);
  const navOpen = sheet === 'nav';

  /* Any navigation closes both sheets: a link, the back button, ⌘K. */
  useEffect(() => {
    setSheet(null);
  }, [location.pathname, location.search]);

  /* The menu covers the page under the bar: the page stops scrolling,
     Tab stays between the menu and its button, Escape closes it and gives
     focus back to the button, and ⌘K closes it for the palette. */
  useEffect(() => {
    if (!navOpen) return;
    navRef.current?.focus();
    const root = document.documentElement;
    const overflow = root.style.overflow;
    root.style.overflow = 'hidden';
    const onKey = (event: KeyboardEvent) => {
      if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === 'k') {
        setSheet(null);
        return;
      }
      if (event.key === 'Tab') {
        const stops = [
          triggerRef.current,
          ...(navRef.current?.querySelectorAll<HTMLElement>(
            'a[href], button',
          ) ?? []),
        ].filter((el): el is HTMLElement => Boolean(el));
        const at = stops.indexOf(document.activeElement as HTMLElement);
        const next = event.shiftKey
          ? at <= 0
            ? stops.length - 1
            : at - 1
          : at === -1 || at === stops.length - 1
            ? 0
            : at + 1;
        event.preventDefault();
        stops[next]?.focus();
        return;
      }
      if (event.key !== 'Escape') return;
      setSheet(null);
      triggerRef.current?.focus();
    };
    document.addEventListener('keydown', onKey);
    return () => {
      root.style.overflow = overflow;
      document.removeEventListener('keydown', onKey);
    };
  }, [navOpen]);
  const locale = account.activeLanguage.value as MarketingLocale;
  const signOutLabel = t('session.confirmLogout', { defaultValue: '退出' });
  const signOut = () => {
    close();
    requestSignOut();
  };

  const siteLinks = [
    { href: localizedMarketingPath('/', locale), label: t('nav.home') },
    { href: localizedMarketingPath('/models', locale), label: t('nav.models') },
    {
      href: getDocsPageURL('/compare/overview', locale),
      label: t('nav.compare'),
    },
  ];

  return (
    <header className='mobile-console-topbar'>
      <button
        aria-expanded={sheet === 'account'}
        aria-haspopup='dialog'
        aria-label={t('console.topbar.account', { defaultValue: '账户' })}
        className='console-topbar__avatar mobile-console-account'
        onClick={() => setSheet('account')}
        type='button'
      >
        <span className='shell-avatar'>
          {account.initial}
          {account.hasUnread ? (
            <span aria-hidden='true' className='shell-avatar__dot' />
          ) : null}
        </span>
        <span className='console-topbar__place'>{account.placeName}</span>
        <ChevronDown
          aria-hidden='true'
          className='console-topbar__chev'
          size={14}
        />
      </button>
      <div className='mobile-console-actions'>
        <StatusCenter placement='inline' />
        <button
          aria-label={t('shell.search.label')}
          className='mobile-console-icon'
          onClick={openCommandPalette}
          type='button'
        >
          <Search aria-hidden='true' size={18} />
        </button>
        {account.balance ? (
          <Link
            aria-label={t('shell.balance', { amount: account.balance })}
            className='console-topbar__balance'
            to='/console/wallet'
          >
            {account.balance}
          </Link>
        ) : null}
        <button
          aria-controls='shell-nav'
          aria-expanded={sheet === 'nav'}
          aria-label={t(sheet === 'nav' ? 'shell.nav.close' : 'shell.nav.open')}
          className='mobile-console-icon mobile-console-menu-trigger'
          onClick={() => setSheet(sheet === 'nav' ? null : 'nav')}
          ref={triggerRef}
          type='button'
        >
          {sheet === 'nav' ? (
            <X aria-hidden='true' size={18} />
          ) : (
            <Menu aria-hidden='true' size={18} />
          )}
        </button>
      </div>

      <Modal
        body={
          <div className='shell-sheet'>
            <div className='shell-menu__who'>
              <span className='shell-avatar'>{account.initial}</span>
              <span>
                <b>{account.viewerName}</b>
                {account.email ? <small>{account.email}</small> : null}
              </span>
            </div>
            {account.canSwitchProject ? (
              <ProjectSwitcher onNavigate={close} />
            ) : null}
            <div className='shell-sheet__group'>
              {account.showWallet ? (
                <SheetRow
                  icon={<Wallet aria-hidden='true' size={17} />}
                  meta={account.balance}
                  onClick={close}
                  to='/console/wallet'
                >
                  {t('nav.wallet', { defaultValue: '钱包' })}
                </SheetRow>
              ) : null}
              <SheetRow
                icon={<Settings aria-hidden='true' size={17} />}
                onClick={close}
                to='/console/personal'
              >
                {t('nav.personalSettings', { defaultValue: '个人设置' })}
              </SheetRow>
              <SheetRow
                icon={<Bell aria-hidden='true' size={17} />}
                meta={
                  account.hasUnread ? (
                    <span aria-hidden='true' className='shell-menu__dot' />
                  ) : null
                }
                onClick={() => {
                  close();
                  openWhatsNewDialog();
                }}
              >
                {t('console.topbar.updates', { defaultValue: '最新动态' })}
              </SheetRow>
              <SheetRow
                icon={<CircleHelp aria-hidden='true' size={17} />}
                onClick={() => {
                  close();
                  openHelpSheet();
                }}
              >
                {t('console.topbar.helpSheet', { defaultValue: '帮助与支持' })}
              </SheetRow>
            </div>
            <div
              aria-label={t('common.changeLanguage')}
              className='shell-sheet__segment'
              role='group'
            >
              {LANGUAGE_OPTIONS.map((option) => (
                <button
                  data-owns-chrome
                  aria-pressed={option.value === account.activeLanguage.value}
                  key={option.value}
                  onClick={() => account.changeLanguage(option.value)}
                  type='button'
                >
                  {option.label}
                </button>
              ))}
            </div>
            <div
              aria-label={t('shell.account.theme')}
              className='shell-sheet__segment'
              role='group'
            >
              {(['light', 'dark'] as const).map((mode) => (
                <button
                  data-owns-chrome
                  aria-pressed={account.isDark === (mode === 'dark')}
                  key={mode}
                  onClick={() => account.setTheme(mode)}
                  type='button'
                >
                  {t(`page.console.personal.theme.${mode}`)}
                </button>
              ))}
            </div>
            <button
              className='shell-sheet__row shell-sheet__row--danger'
              onClick={signOut}
              type='button'
            >
              <LogOut aria-hidden='true' size={17} />
              <span className='shell-sheet__label'>{signOutLabel}</span>
            </button>
          </div>
        }
        onOpenChange={(open) => setSheet(open ? 'account' : null)}
        open={sheet === 'account'}
        title={t('console.topbar.account', { defaultValue: '账户' })}
      />

      {sheet === 'nav' ? (
        <nav
          aria-label={t('shell.nav.title')}
          className='shell-nav'
          id='shell-nav'
          ref={navRef}
          tabIndex={-1}
        >
          {sections.map((section) => (
            <section className='shell-nav__section' key={section.key}>
              <h3>{section.label}</h3>
              {section.items.map((item) =>
                item.href ? (
                  <a
                    className='shell-nav__row'
                    href={item.href}
                    key={item.itemKey}
                    onClick={close}
                    rel='noopener noreferrer'
                    target='_blank'
                  >
                    {getLucideIcon(item.iconKey, false)}
                    <span>{item.label}</span>
                    <ArrowUpRight aria-hidden='true' size={14} />
                  </a>
                ) : (
                  <Link
                    aria-current={
                      isNavigationPathActive(location.pathname, item.to ?? '')
                        ? 'page'
                        : undefined
                    }
                    className='shell-nav__row'
                    key={item.itemKey}
                    onClick={close}
                    onFocus={() => preloadConsoleRoute(item.to ?? '/console')}
                    to={item.to ?? '/console'}
                  >
                    {getLucideIcon(item.iconKey, false)}
                    <span>{item.label}</span>
                  </Link>
                ),
              )}
            </section>
          ))}
          <div className='shell-nav__foot'>
            <span aria-label={t('shell.siteLinks')} className='shell-nav__site'>
              {siteLinks.map((link, index) => (
                <Fragment key={link.label}>
                  {index ? <span aria-hidden='true'>·</span> : null}
                  <a href={link.href}>{link.label}</a>
                </Fragment>
              ))}
            </span>
            <button
              className='shell-nav__signout'
              onClick={signOut}
              type='button'
            >
              {t('shell.signOut')}
            </button>
          </div>
        </nav>
      ) : null}
      {signOutDialog}
    </header>
  );
};

export default MobileConsoleChrome;
