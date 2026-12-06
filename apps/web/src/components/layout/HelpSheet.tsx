/* Help and support, one list for desktop and phone: a centered dialog on a
 * desktop, a bottom sheet below 768px. The account menu opens it on a desktop
 * and the account sheet on a phone; the shell mounts it once.
 *
 * The quiet rows at the end are the build's own: its version and changelog,
 * its source (AGPL-3.0 asks a network service to offer that to its users),
 * the GitHub star and issue shortcuts, and the upstream notice. */
import {
  Activity,
  BookOpen,
  Flag,
  Mail,
  Send,
  type LucideIcon,
} from 'lucide-react';
import { useCallback, useEffect, useState, type ReactNode } from 'react';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router-dom';
import { preloadConsoleRoute } from './routePreload';
import { useStatus } from '../../context/Status';
import {
  getCommunityPlatform,
  getCommunityURL,
  getDocsBaseURL,
  getSupportEmail,
} from '../../helpers/brandUrls';
import { githubNewIssueURL } from '../../helpers/sourceLinks';
import {
  starSource,
  takeSourceStarResultFromLocation,
  type SourceStarOutcome,
} from '../../helpers/sourceStar';
import { UPSTREAM_NOTICE, UPSTREAM_URL } from '../../helpers/upstream';
import { showError, showSuccess } from '../../helpers/utils';
import { useSidebar } from '../../hooks/common/useSidebar';
import { formatVersionLabel } from '../announcements/versionLabel';
import { openWhatsNewDialog } from '../announcements/whatsNewChannel';
import { openReportProblem } from '../support/reportChannel';
import { Modal } from '../ui/modal';

const HELP_OPEN_EVENT = 'lazu:open-help';

export const openHelpSheet = () => {
  window.dispatchEvent(new CustomEvent(HELP_OPEN_EVENT));
};

type RowProps = {
  children: ReactNode;
  hint?: ReactNode;
  icon?: LucideIcon;
  outbound?: boolean;
};

const RowBody = ({ children, hint, icon: Icon, outbound }: RowProps) => (
  <>
    {Icon ? <Icon aria-hidden='true' size={17} /> : null}
    <span className='help-sheet__text'>
      <span>{children}</span>
      {hint ? <small>{hint}</small> : null}
    </span>
    {outbound ? (
      <span aria-hidden='true' className='help-sheet__out'>
        ↗
      </span>
    ) : null}
  </>
);

const HelpSheet = () => {
  const { t } = useTranslation();
  const statusState = useStatus();
  const status = statusState?.status;
  const { isModuleVisible } = useSidebar();
  const [open, setOpen] = useState(false);

  useEffect(() => {
    const show = () => setOpen(true);
    window.addEventListener(HELP_OPEN_EVENT, show);
    return () => window.removeEventListener(HELP_OPEN_EVENT, show);
  }, []);

  const reportStar = useCallback(
    (outcome: SourceStarOutcome) => {
      if (outcome === 'starred') {
        showSuccess(
          t('console.topbar.starDone', { defaultValue: '已点 Star，谢谢！' }),
        );
      } else if (outcome === 'already') {
        showSuccess(
          t('console.topbar.starAlready', {
            defaultValue: '你已经点过 Star，谢谢！',
          }),
        );
      } else if (outcome === 'failed') {
        showError(
          t('console.topbar.starFailed', {
            defaultValue: '没能在 GitHub 点上 Star。',
          }),
        );
      }
    },
    [t],
  );
  /* A blocked popup sends the whole page on the trip; it comes back with the
     outcome in the address. */
  useEffect(() => {
    const returned = takeSourceStarResultFromLocation();
    if (returned) reportStar(returned);
  }, [reportStar]);

  const docsHref =
    import.meta.env.VITE_BRAND_DOCS_URL ||
    status?.docs_link ||
    getDocsBaseURL();
  const communityHref = getCommunityURL();
  const communityName = getCommunityPlatform(communityHref);
  const supportEmail = getSupportEmail();
  const showModelStatus = isModuleVisible('workspace', 'channel_health');
  const versionLabel = formatVersionLabel(status?.version);
  const sourceHref = status?.source_url;
  const issueHref = githubNewIssueURL(sourceHref);
  const canStar = Boolean(status?.source_star);
  const close = () => setOpen(false);

  const outbound = (href: string, body: ReactNode, quiet = false) => (
    <a
      className={`help-sheet__item${quiet ? ' help-sheet__item--quiet' : ''}`}
      href={href}
      onClick={close}
      rel='noopener noreferrer'
      target='_blank'
    >
      {body}
    </a>
  );

  return (
    <Modal
      body={
        <nav
          aria-label={t('console.topbar.helpSheet', {
            defaultValue: '帮助与支持',
          })}
          className='help-sheet'
        >
          {communityHref
            ? outbound(
                communityHref,
                <RowBody icon={Send} outbound>
                  {communityName
                    ? t('console.topbar.communityNamed', {
                        defaultValue: '{{name}} 交流群',
                        name: communityName,
                      })
                    : t('console.topbar.community', {
                        defaultValue: '加入社区',
                      })}
                </RowBody>,
              )
            : null}
          {outbound(
            docsHref,
            <RowBody icon={BookOpen} outbound>
              {t('nav.docs', { defaultValue: '文档' })}
            </RowBody>,
          )}
          {showModelStatus ? (
            <Link
              className='help-sheet__item'
              onClick={close}
              onFocus={() => preloadConsoleRoute('/console/health')}
              onPointerEnter={() => preloadConsoleRoute('/console/health')}
              to='/console/health'
            >
              <RowBody icon={Activity}>
                {t('nav.modelStatus', { defaultValue: '模型状态' })}
              </RowBody>
            </Link>
          ) : null}
          <button
            className='help-sheet__item'
            onClick={() => {
              close();
              openReportProblem();
            }}
            type='button'
          >
            <RowBody icon={Flag}>
              {t('console.topbar.reportProblem', { defaultValue: '报告问题' })}
            </RowBody>
          </button>
          <a
            className='help-sheet__item'
            href={`mailto:${supportEmail}`}
            onClick={close}
          >
            <RowBody hint={supportEmail} icon={Mail}>
              {t('console.topbar.contactSupport', { defaultValue: '联系支持' })}
            </RowBody>
          </a>

          <div className='help-sheet__quiet'>
            {versionLabel ? (
              <button
                className='help-sheet__item help-sheet__item--quiet'
                onClick={() => {
                  close();
                  openWhatsNewDialog();
                }}
                type='button'
              >
                <RowBody>
                  {t('console.topbar.changelog', { defaultValue: '更新日志' })}
                  <span className='help-sheet__version'>{versionLabel}</span>
                </RowBody>
              </button>
            ) : null}
            {sourceHref
              ? outbound(
                  sourceHref,
                  <RowBody outbound>
                    {t('console.topbar.source', { defaultValue: '源代码' })}
                  </RowBody>,
                  true,
                )
              : null}
            {canStar ? (
              <button
                className='help-sheet__item help-sheet__item--quiet'
                onClick={() => {
                  close();
                  void starSource().then(reportStar);
                }}
                type='button'
              >
                <RowBody>
                  {t('console.topbar.star', {
                    defaultValue: '到 GitHub 点个 Star',
                  })}
                </RowBody>
              </button>
            ) : null}
            {issueHref
              ? outbound(
                  issueHref,
                  <RowBody outbound>
                    {t('console.topbar.reportIssue', {
                      defaultValue: '反馈问题',
                    })}
                  </RowBody>,
                  true,
                )
              : null}
            {outbound(
              UPSTREAM_URL,
              <RowBody outbound>{UPSTREAM_NOTICE}</RowBody>,
              true,
            )}
          </div>
        </nav>
      }
      onOpenChange={setOpen}
      open={open}
      title={t('console.topbar.helpSheet', { defaultValue: '帮助与支持' })}
    />
  );
};

export default HelpSheet;
