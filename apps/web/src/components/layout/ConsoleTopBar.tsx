/* The console's top bar on a desktop (brand/console.md §1, Shell 2).
 *
 * One 58px bar across the window, above the sidebar. Left: the account
 * button, named after where the reader is standing (the project, or the
 * account itself); its menu holds the project switch, wallet, settings,
 * language, theme, updates, help and sign-out. Centre: search, which opens
 * the ⌘K palette. Right: the public site's four pages, the balance and the
 * one top-up button. */
import {
  ArrowLeftRight,
  Bell,
  Check,
  ChevronDown,
  ChevronRight,
  CircleHelp,
  Globe2,
  LogOut,
  Moon,
  Search,
  Settings,
  Sun,
  Wallet,
} from 'lucide-react';
import { useRef, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link, useNavigate } from 'react-router-dom';
import './console-topbar.css';
import { isApplePlatform, openCommandPalette } from './commandChannel';
import { LANGUAGE_OPTIONS } from './headerbar/ChromeControls';
import { openHelpSheet } from './HelpSheet';
import { preloadConsoleRoute } from './routePreload';
import { useConsoleNav } from './useConsoleNav';
import { useShellAccount } from './useShellAccount';
import { useSignOut } from './useSignOut';
import { ProjectSwitcher } from '../../features/projects/components/ProjectSwitcher';
import { getDocsPageURL } from '../../helpers/brandUrls';
import {
  localizedMarketingPath,
  type MarketingLocale,
} from '../../helpers/marketingLocale';
import { openWhatsNewDialog } from '../announcements/whatsNewChannel';
import { Button } from '../ui/button';
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSub,
  DropdownMenuSubTrigger,
  DropdownMenuTrigger,
} from '../ui/dropdown-menu';

const ConsoleTopBar = () => {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const account = useShellAccount();
  const { docsHref } = useConsoleNav();
  const { requestSignOut, signOutDialog } = useSignOut();
  const accountRef = useRef<HTMLButtonElement>(null);
  const [switcherOpen, setSwitcherOpen] = useState(false);
  const locale = account.activeLanguage.value as MarketingLocale;

  /* A menu item is not an anchor, so the document-level prefetcher never
     sees it: start the route's chunk on hover, not on the click. */
  const go = (to: string) => {
    preloadConsoleRoute(to);
    navigate(to);
  };
  const prefetch = (to: string) => ({
    onFocus: () => preloadConsoleRoute(to),
    onMouseEnter: () => preloadConsoleRoute(to),
  });

  const siteLinks = [
    { href: localizedMarketingPath('/', locale), label: t('nav.home') },
    { href: localizedMarketingPath('/models', locale), label: t('nav.models') },
    { href: docsHref, label: t('nav.docs'), outbound: true },
    {
      href: getDocsPageURL('/compare/overview', locale),
      label: t('nav.compare'),
      outbound: true,
    },
  ];

  return (
    <header className='console-topbar'>
      <div className='console-topbar__left'>
        <DropdownMenu>
          <DropdownMenuTrigger>
            <button
              aria-label={t('console.topbar.account', { defaultValue: '账户' })}
              className='console-topbar__avatar'
              data-owns-chrome=''
              ref={accountRef}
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
          </DropdownMenuTrigger>
          <DropdownMenuContent align='start' className='shell-menu'>
            <div className='shell-menu__who'>
              <span className='shell-avatar'>{account.initial}</span>
              <span>
                <b>{account.viewerName}</b>
                {account.email ? <small>{account.email}</small> : null}
              </span>
            </div>
            {account.canSwitchProject ? (
              <DropdownMenuItem onSelect={() => setSwitcherOpen(true)}>
                <ArrowLeftRight aria-hidden='true' size={15} />
                <span>{t('shell.account.switchProject')}</span>
                <span className='shell-menu__meta'>{account.placeName}</span>
              </DropdownMenuItem>
            ) : null}
            {account.showWallet ? (
              <DropdownMenuItem
                {...prefetch('/console/wallet')}
                onSelect={() => go('/console/wallet')}
              >
                <Wallet aria-hidden='true' size={15} />
                <span>{t('nav.wallet', { defaultValue: '钱包' })}</span>
                {account.balance ? (
                  <span className='shell-menu__meta shell-menu__meta--mono'>
                    {account.balance}
                  </span>
                ) : null}
              </DropdownMenuItem>
            ) : null}
            <DropdownMenuItem
              {...prefetch('/console/personal')}
              onSelect={() => go('/console/personal')}
            >
              <Settings aria-hidden='true' size={15} />
              <span>
                {t('nav.personalSettings', { defaultValue: '个人设置' })}
              </span>
            </DropdownMenuItem>
            <div className='shell-menu__rule' />
            <DropdownMenuSub>
              <DropdownMenuSubTrigger>
                <Globe2 aria-hidden='true' size={15} />
                <span>{t('common.changeLanguage')}</span>
                <span className='shell-menu__meta'>
                  {account.activeLanguage.label}
                </span>
                <ChevronRight aria-hidden='true' size={14} />
              </DropdownMenuSubTrigger>
              <DropdownMenuContent
                align='start'
                className='shell-menu'
                side='right'
                sideOffset={4}
              >
                {LANGUAGE_OPTIONS.map((option) => (
                  <DropdownMenuItem
                    key={option.value}
                    onSelect={() => account.changeLanguage(option.value)}
                  >
                    <span>{option.label}</span>
                    {option.value === account.activeLanguage.value ? (
                      <Check
                        aria-hidden='true'
                        className='shell-menu__check'
                        size={14}
                      />
                    ) : null}
                  </DropdownMenuItem>
                ))}
              </DropdownMenuContent>
            </DropdownMenuSub>
            <DropdownMenuItem
              onSelect={() =>
                account.setTheme(account.isDark ? 'light' : 'dark')
              }
            >
              {account.isDark ? (
                <Moon aria-hidden='true' size={15} />
              ) : (
                <Sun aria-hidden='true' size={15} />
              )}
              <span>{t('shell.account.theme')}</span>
              <span className='shell-menu__meta'>
                {t(
                  account.isDark
                    ? 'page.console.personal.theme.dark'
                    : 'page.console.personal.theme.light',
                )}
              </span>
            </DropdownMenuItem>
            <DropdownMenuItem onSelect={() => openWhatsNewDialog()}>
              <Bell aria-hidden='true' size={15} />
              <span>
                {t('console.topbar.updates', { defaultValue: '最新动态' })}
              </span>
              {account.hasUnread ? (
                <span aria-hidden='true' className='shell-menu__dot' />
              ) : null}
            </DropdownMenuItem>
            <DropdownMenuItem onSelect={() => openHelpSheet()}>
              <CircleHelp aria-hidden='true' size={15} />
              <span>
                {t('console.topbar.helpSheet', { defaultValue: '帮助与支持' })}
              </span>
            </DropdownMenuItem>
            <div className='shell-menu__rule' />
            <DropdownMenuItem
              className='shell-menu__danger'
              onSelect={requestSignOut}
            >
              <LogOut aria-hidden='true' size={15} />
              <span>
                {t('session.confirmLogout', { defaultValue: '退出' })}
              </span>
            </DropdownMenuItem>
          </DropdownMenuContent>
        </DropdownMenu>
        {account.canSwitchProject ? (
          <ProjectSwitcher
            anchor={accountRef}
            onOpenChange={setSwitcherOpen}
            open={switcherOpen}
          />
        ) : null}
      </div>

      <button
        aria-keyshortcuts='Meta+K Control+K'
        className='console-topbar__search'
        data-owns-chrome=''
        onClick={openCommandPalette}
        type='button'
      >
        <Search aria-hidden='true' size={14} />
        <span>{t('shell.search.placeholder')}</span>
        <kbd>{isApplePlatform() ? '⌘K' : 'Ctrl K'}</kbd>
      </button>

      <div className='console-topbar__right'>
        <nav
          aria-label={t('shell.siteLinks')}
          className='console-topbar__links'
        >
          {siteLinks.map((link) => (
            <a
              href={link.href}
              key={link.label}
              rel={link.outbound ? 'noopener noreferrer' : undefined}
              target={link.outbound ? '_blank' : undefined}
            >
              {link.label}
            </a>
          ))}
        </nav>
        {account.showWallet ? (
          <>
            <span aria-hidden='true' className='console-topbar__divider' />
            {account.balance ? (
              <Link
                aria-label={t('shell.balance', {
                  amount: account.balance,
                })}
                className='console-topbar__balance'
                to='/console/wallet'
              >
                {account.balance}
              </Link>
            ) : null}
            <Button
              render={<Link to='/console/wallet' />}
              size='sm'
              variant='secondary'
            >
              {t('shell.topUp')}
            </Button>
          </>
        ) : null}
      </div>
      {signOutDialog}
    </header>
  );
};

export default ConsoleTopBar;
