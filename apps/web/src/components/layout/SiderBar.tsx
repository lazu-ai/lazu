/* The console's sidebar on a desktop (brand/console.md §1, Shell 2): the
 * navigation under the top bar, 208px wide or folded to a 56px icon rail
 * (⌘B / Ctrl+B, or the button by the first group's name). Folded, every
 * entry names itself in a tooltip. The foot carries the wordmark (the mark
 * alone when folded), which leads to the gateway's home, and sign-out. */
import {
  ArrowUpRight,
  BookOpen,
  LogOut,
  PanelLeftClose,
  PanelLeftOpen,
} from 'lucide-react';
import { Fragment, type ReactElement } from 'react';
import { useTranslation } from 'react-i18next';
import { Link, useLocation } from 'react-router-dom';
import { isNavigationPathActive } from './routeMeta';
import { preloadConsoleRoute } from './routePreload';
import { useConsoleNav, type ConsoleNavItem } from './useConsoleNav';
import { useSignOut } from './useSignOut';
import { LazuMark, ThemedBrandLogo } from '../../brand';
import { useProject } from '../../features/projects/ProjectContext';
import { getLucideIcon } from '../../helpers/lucide';
import { useMinimumLoadingTime } from '../../hooks/common/useMinimumLoadingTime';
import { Tooltip } from '../ui/tooltip';
/* The `.pj-sidefoot` role row is drawn on every console page, so the sidebar
   imports its styles rather than relying on a project page to. */
import '../../features/projects/projects.css';

type SiderBarProps = {
  collapsed: boolean;
  onToggle: () => void;
};

const SiderBar = ({ collapsed, onToggle }: SiderBarProps) => {
  const { t } = useTranslation();
  const location = useLocation();
  const { gatewayHref, loading, sections } = useConsoleNav();
  const showSkeleton = useMinimumLoadingTime(loading, 200);
  const { requestSignOut, signOutDialog } = useSignOut();
  const project = useProject();
  const projectShared = project.enabled && Boolean(project.current?.isShared);

  const tip = (label: string, node: ReactElement) =>
    collapsed ? (
      <Tooltip content={label} side='right'>
        {node}
      </Tooltip>
    ) : (
      node
    );

  const renderItem = (item: ConsoleNavItem) => {
    if (item.href) {
      return tip(
        item.label,
        <a
          aria-label={collapsed ? item.label : undefined}
          className='sidebar-v2__item'
          href={item.href}
          rel='noopener noreferrer'
          target='_blank'
        >
          <span className='sidebar-v2__item-icon'>
            <BookOpen aria-hidden='true' size={16} />
          </span>
          <span className='sidebar-v2__item-label'>{item.label}</span>
          <ArrowUpRight
            aria-hidden='true'
            className='sidebar-v2__item-external'
            size={13}
          />
        </a>,
      );
    }
    const to = item.to ?? '/console';
    const isActive = isNavigationPathActive(location.pathname, to);
    return tip(
      item.label,
      <Link
        aria-current={isActive ? 'page' : undefined}
        aria-label={collapsed ? item.label : undefined}
        className={`sidebar-v2__item${isActive ? ' is-active' : ''}`}
        onFocus={() => preloadConsoleRoute(to)}
        onMouseEnter={() => preloadConsoleRoute(to)}
        to={to}
      >
        <span className='sidebar-v2__item-icon'>
          {getLucideIcon(item.iconKey, isActive)}
        </span>
        <span className='sidebar-v2__item-label'>{item.label}</span>
        {item.leavesConsole ? (
          <ArrowUpRight
            aria-hidden='true'
            className='sidebar-v2__item-external'
            size={13}
          />
        ) : null}
      </Link>,
    );
  };

  const toggleLabel = collapsed
    ? t('shell.sidebar.expand')
    : t('shell.sidebar.collapse');
  const toggle = tip(
    toggleLabel,
    <button
      aria-expanded={!collapsed}
      aria-keyshortcuts='Meta+B Control+B'
      aria-label={toggleLabel}
      className='sidebar-v2__toggle'
      onClick={onToggle}
      type='button'
    >
      {collapsed ? (
        <PanelLeftOpen aria-hidden='true' size={15} />
      ) : (
        <PanelLeftClose aria-hidden='true' size={15} />
      )}
    </button>,
  );

  const signOutLabel = t('session.confirmLogout', { defaultValue: '退出' });

  return (
    <nav
      aria-label={t('shell.sidebar.label')}
      className='sidebar-v2'
      data-collapsed={collapsed || undefined}
    >
      <div className='sidebar-v2__content'>
        {showSkeleton ? (
          <div className='sidebar-v2__head'>{toggle}</div>
        ) : (
          sections.map((section, index) => (
            <section className='sidebar-v2__section' key={section.key}>
              <div className='sidebar-v2__head'>
                <span className='sidebar-v2__label'>{section.label}</span>
                {index === 0 ? toggle : null}
              </div>
              {section.items.map((item) => (
                <Fragment key={item.itemKey}>{renderItem(item)}</Fragment>
              ))}
            </section>
          ))
        )}
      </div>

      {projectShared && !collapsed ? (
        <div className='pj-sidefoot'>
          <span className='pj-sidefoot__who'>
            <span className='pj-av'>
              {(project.viewerName.trim()[0] || '?').toUpperCase()}
            </span>
            {project.viewerName}
          </span>
          <span
            className='pj-badge'
            data-tone={project.isManager ? 'evi' : undefined}
          >
            {t(`projects.role.${project.role}`)}
          </span>
        </div>
      ) : null}

      <div className='sidebar-v2__footer'>
        {tip(
          'Lazu',
          <Link
            aria-label='Lazu'
            className='sidebar-v2__brand'
            to={gatewayHref}
          >
            {collapsed ? (
              <LazuMark size={16} />
            ) : (
              <ThemedBrandLogo alt='Lazu' size='inline' />
            )}
          </Link>,
        )}
        {tip(
          signOutLabel,
          <button
            aria-label={signOutLabel}
            className='sidebar-v2__logout'
            onClick={requestSignOut}
            type='button'
          >
            <LogOut aria-hidden='true' size={15} />
          </button>,
        )}
      </div>
      {signOutDialog}
    </nav>
  );
};

export default SiderBar;
