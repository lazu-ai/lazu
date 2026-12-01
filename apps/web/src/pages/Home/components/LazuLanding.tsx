/*
Copyright (C) 2025 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

For commercial licensing, please contact support@quantumnous.com
*/

import { useEffect, useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link } from 'react-router-dom';
import { AmbientBackdrop } from './AmbientBackdrop';
import coastal1200Avif from '../../../assets/home/coastal-pavilion-1200.avif';
import coastal1200Webp from '../../../assets/home/coastal-pavilion-1200.webp';
import coastal1800Avif from '../../../assets/home/coastal-pavilion-1800.avif';
import coastal1800Webp from '../../../assets/home/coastal-pavilion-1800.webp';
import coastal2560Avif from '../../../assets/home/coastal-pavilion-2560.avif';
import coastal2560Webp from '../../../assets/home/coastal-pavilion-2560.webp';
import coastalMp4Hd from '../../../assets/home/coastal-pavilion-loop-2560.mp4';
import coastalWebmHd from '../../../assets/home/coastal-pavilion-loop-2560.webm';
import coastalMp4 from '../../../assets/home/coastal-pavilion-loop.mp4';
import coastalWebm from '../../../assets/home/coastal-pavilion-loop.webm';
import viaduct1200Avif from '../../../assets/home/mist-bay-viaduct-1200.avif';
import viaduct1200Webp from '../../../assets/home/mist-bay-viaduct-1200.webp';
import viaduct1800Avif from '../../../assets/home/mist-bay-viaduct-1800.avif';
import viaduct1800Webp from '../../../assets/home/mist-bay-viaduct-1800.webp';
import viaductAudio from '../../../assets/home/mist-bay-viaduct-ambient.m4a';
import viaductMp4 from '../../../assets/home/mist-bay-viaduct-loop.mp4';
import viaductWebm from '../../../assets/home/mist-bay-viaduct-loop.webm';
import mirror1200Avif from '../../../assets/home/pavilion-mirror-1200.avif';
import mirror1200Webp from '../../../assets/home/pavilion-mirror-1200.webp';
import mirror1800Avif from '../../../assets/home/pavilion-mirror-1800.avif';
import mirror1800Webp from '../../../assets/home/pavilion-mirror-1800.webp';
import mirrorMp4 from '../../../assets/home/pavilion-mirror-loop.mp4';
import mirrorWebm from '../../../assets/home/pavilion-mirror-loop.webm';
import { useStatus } from '../../../context/Status';
import { useActualTheme } from '../../../context/Theme';
import { getDocsHomeURL, getDocsPageURL } from '../../../helpers/brandUrls';
import { usePublishedSource } from '../../../hooks/common/usePublishedSource';
import '../../../styles/fonts.css';
import '../lazu-landing.css';

type Bar = { label: string; top: string };
type SessionRow = { cache: string; meta: string; title: string };
type Fact = { k: string; v: string };
type DeckItem = {
  body: string;
  code: string;
  facts: Fact[];
  headline: string;
  sub: string;
  tag: string;
  title: string;
};
type MediaStep = { label: string; value: string };
type Tool = { badge: string; highlight?: boolean; name: string; slug?: string };
type FaqItem = { a: string; q: string };

const asArray = <T,>(value: unknown): T[] =>
  Array.isArray(value) ? value : [];

/* The figures the owner chose to print as they stand on the final design
   (1 December 2026). They are not read from any endpoint: the backend has no
   per-endpoint seven-day aggregate yet. Replace this list with live data
   when one exists. */
const AVAILABILITY = [
  { path: '/v1/messages', tone: 'ok', value: '99.9%' },
  { path: '/v1/responses', tone: 'ok', value: '99.8%' },
  { path: '/v1/chat/completions', tone: 'ok', value: '99.9%' },
  { path: '/v1beta/*', tone: 'warn', value: '99.2%' },
  { path: '/v1/videos', tone: 'ok', value: '99.6%' },
] as const;

/* Bar heights and shades of the four-turn cache drawing (an illustration,
   labelled with its own figures in the copy). */
const BARS = [
  { height: 34, shade: 'low' },
  { height: 78, shade: 'mid' },
  { height: 84, shade: 'mid' },
  { height: 96, shade: 'peak' },
] as const;

const photoSet = (
  avif: [string, string] | [string, string, string],
  webp: [string, string] | [string, string, string],
) => ({
  avif:
    avif.length === 3
      ? `${avif[0]} 1200w, ${avif[1]} 1800w, ${avif[2]} 2560w`
      : `${avif[0]} 1200w, ${avif[1]} 1800w`,
  src: webp[webp.length - 1],
  webp:
    webp.length === 3
      ? `${webp[0]} 1200w, ${webp[1]} 1800w, ${webp[2]} 2560w`
      : `${webp[0]} 1200w, ${webp[1]} 1800w`,
});

const PHOTOS = {
  coastal: photoSet(
    [coastal1200Avif, coastal1800Avif, coastal2560Avif],
    [coastal1200Webp, coastal1800Webp, coastal2560Webp],
  ),
  mirror: photoSet(
    [mirror1200Avif, mirror1800Avif],
    [mirror1200Webp, mirror1800Webp],
  ),
  viaduct: photoSet(
    [viaduct1200Avif, viaduct1800Avif],
    [viaduct1200Webp, viaduct1800Webp],
  ),
};

/* The home page is drawn on the black ground in either theme, so the
   browser chrome stays black while it is open. The theme provider rewrites
   the colour whenever the theme settles; the observer puts black back. */
const useBlackThemeColor = () => {
  const actualTheme = useActualTheme();
  useEffect(() => {
    const meta = document.querySelector<HTMLMetaElement>(
      'meta[name="theme-color"]',
    );
    if (!meta) return undefined;
    const paint = () => {
      if (meta.content !== '#000000') meta.content = '#000000';
    };
    paint();
    const observer = new MutationObserver(paint);
    observer.observe(meta, { attributeFilter: ['content'] });
    return () => {
      observer.disconnect();
      meta.content = actualTheme === 'dark' ? '#0f0f11' : '#ffffff';
    };
  }, [actualTheme]);
};

/* Docs locales follow the reader's language; English docs have no prefix. */
const docsLocaleOf = (language: string) => {
  const lang = language.toLowerCase();
  if (lang === 'zh-tw' || lang === 'zh-hant') return 'zh-TW';
  if (lang.startsWith('zh')) return 'zh';
  if (lang.startsWith('ja')) return 'ja';
  return '';
};

const LazuLanding = () => {
  const { i18n, t } = useTranslation('marketing');
  const statusState = useStatus();
  const sourceURL = usePublishedSource().url;
  const [deck, setDeck] = useState(0);
  useBlackThemeColor();

  const docsLocale = docsLocaleOf(i18n.language || 'en');

  const docsLink = useMemo(
    () =>
      import.meta.env.VITE_BRAND_DOCS_URL ||
      statusState?.status?.docs_link ||
      getDocsHomeURL(docsLocale),
    [statusState, docsLocale],
  );
  const integrationHref = (slug: string) =>
    getDocsPageURL(`/integrations/${slug}`, docsLocale);

  /* The code sample names this deployment's API address. The prerender and
     the first client render use the hosted default (as the generated llms.txt
     does); the address the deployment reports replaces it once it is known. */
  const serverAddress = statusState?.status?.server_address;
  const [apiBase, setApiBase] = useState('https://api.lazu.ai');
  useEffect(() => {
    if (serverAddress) setApiBase(serverAddress.replace(/\/+$/, ''));
  }, [serverAddress]);

  const bars = asArray<Bar>(
    t('landing.agents.affinity.bars', { returnObjects: true }),
  );
  const sessionRows = asArray<SessionRow>(
    t('landing.agents.sessions.rows', { returnObjects: true }),
  );
  const deckItems = asArray<DeckItem>(
    t('landing.features.items', { base: apiBase, returnObjects: true }),
  );
  const mediaSteps = asArray<MediaStep>(
    t('landing.media.steps', { returnObjects: true }),
  );
  const tools = asArray<Tool>(
    t('landing.ecosystem.items', { returnObjects: true }),
  );
  const compareHead = asArray<string>(
    t('landing.compare.head', { returnObjects: true }),
  );
  const compareRows = asArray<string[]>(
    t('landing.compare.rows', { returnObjects: true }),
  );
  const faqs = asArray<FaqItem>(
    t('landing.faq.items', { returnObjects: true }),
  );
  const deploymentDocs = `${sourceURL.replace(/\/+$/, '')}/blob/main/docs/DEPLOYMENT.md`;

  return (
    <div className='lazu-home'>
      {/* ---- Hero: the photograph carries the statement ---- */}
      <section className='lazu-home__hero' id='top'>
        <AmbientBackdrop
          alt={t('landing.hero.imageAlt')}
          deferVideo
          eager
          photo={PHOTOS.coastal}
          videoMp4={coastalMp4}
          videoMp4Hd={coastalMp4Hd}
          videoWebm={coastalWebm}
          videoWebmHd={coastalWebmHd}
        />
        <div className='lazu-home__hero-shade' />
        <div className='lazu-home__hero-copy'>
          <div className='lazu-home__wrap lazu-home__hero-stack'>
            <p className='lazu-home__mono lazu-home__hero-eyebrow'>
              {t('landing.hero.eyebrow')}
            </p>
            <h1 className='lazu-home__headline'>
              {t('landing.hero.headline')}
              <br />
              {t('landing.hero.headlineEm')}
            </h1>
            <p className='lazu-home__lede'>{t('landing.hero.lede')}</p>
            <div className='lazu-home__cta-row'>
              <Link
                className='lazu-home__btn lazu-home__btn--solid'
                to='/login'
                viewTransition
              >
                {t('landing.hero.ctaPrimary')}
              </Link>
              <a
                className='lazu-home__btn lazu-home__btn--line'
                href={docsLink}
              >
                {t('landing.hero.ctaSecondary')}
              </a>
            </div>
          </div>
        </div>
      </section>

      {/* ---- Seven-day endpoint availability ---- */}
      <section className='lazu-home__uptime'>
        <div className='lazu-home__wrap lazu-home__mono lazu-home__uptime-row'>
          <span className='lazu-home__uptime-label'>
            {t('landing.availability.label')}
          </span>
          <div className='lazu-home__uptime-items'>
            {AVAILABILITY.map((item) => (
              <span className='lazu-home__uptime-item' key={item.path}>
                {item.path}
                <strong className={`lazu-home__tone-${item.tone}`}>
                  {item.tone === 'ok' ? '●' : '◆'} {item.value}
                </strong>
              </span>
            ))}
          </div>
        </div>
      </section>

      {/* ---- Two things solved for long-running agents ---- */}
      <section className='lazu-home__section lazu-home__section--agents'>
        <div className='lazu-home__wrap lazu-home__stack-30'>
          <div className='lazu-home__head'>
            <div>
              <p className='lazu-home__mono lazu-home__eyebrow'>
                {t('landing.agents.eyebrow')}
              </p>
              <h2 className='lazu-home__h2 lazu-home__h2--lg'>
                {t('landing.agents.title')}
              </h2>
            </div>
            <span className='lazu-home__mono lazu-home__aside'>
              {t('landing.agents.note')}
            </span>
          </div>

          <div className='lazu-home__pair'>
            <article className='lazu-home__card'>
              <div className='lazu-home__card-copy'>
                <div className='lazu-home__card-top'>
                  <span className='lazu-home__mono lazu-home__chip'>
                    <i className='lazu-home__dot' aria-hidden='true' />
                    {t('landing.agents.affinity.tag')}
                  </span>
                  <span className='lazu-home__mono lazu-home__card-note'>
                    {t('landing.agents.affinity.note')}
                  </span>
                </div>
                <h3 className='lazu-home__h3'>
                  {t('landing.agents.affinity.title')}
                </h3>
                <p className='lazu-home__body'>
                  {t('landing.agents.affinity.body')}
                </p>
              </div>
              <div className='lazu-home__chart'>
                <div className='lazu-home__mono lazu-home__chart-top'>
                  <span>{t('landing.agents.affinity.chartLabel')}</span>
                  <strong className='lazu-home__tone-ok'>
                    {t('landing.agents.affinity.chartPinned')}
                  </strong>
                </div>
                <div className='lazu-home__mono lazu-home__bars'>
                  {BARS.map((bar, index) => (
                    <div className='lazu-home__bar' key={bar.height}>
                      <span className='lazu-home__bar-top'>
                        {bars[index]?.top}
                      </span>
                      <div className='lazu-home__bar-track'>
                        <div
                          className={`lazu-home__bar-fill is-${bar.shade}`}
                          style={{ height: `${bar.height}%` }}
                        />
                      </div>
                      <span className='lazu-home__bar-label'>
                        {bars[index]?.label}
                      </span>
                    </div>
                  ))}
                </div>
                <p className='lazu-home__mono lazu-home__chart-foot'>
                  {t('landing.agents.affinity.foot')}
                </p>
              </div>
            </article>

            <article className='lazu-home__card'>
              <div className='lazu-home__card-copy'>
                <div className='lazu-home__card-top'>
                  <span className='lazu-home__mono lazu-home__chip lazu-home__chip--fill'>
                    {t('landing.agents.sessions.tag')}
                  </span>
                  <span className='lazu-home__mono lazu-home__card-note'>
                    {t('landing.agents.sessions.note')}
                  </span>
                </div>
                <h3 className='lazu-home__h3'>
                  {t('landing.agents.sessions.title')}
                </h3>
                <p className='lazu-home__body'>
                  {t('landing.agents.sessions.body')}
                </p>
              </div>
              <div className='lazu-home__sessions'>
                {sessionRows.map((row, index) => (
                  <div
                    className={`lazu-home__session${index ? ' is-alt' : ''}`}
                    key={row.title}
                  >
                    <div>
                      <p className='lazu-home__session-title'>{row.title}</p>
                      <p className='lazu-home__mono lazu-home__session-meta'>
                        {row.meta}
                      </p>
                    </div>
                    <span className='lazu-home__mono lazu-home__tone-ok lazu-home__session-cache'>
                      {row.cache}
                    </span>
                  </div>
                ))}
                <div className='lazu-home__stop'>
                  <div className='lazu-home__stop-copy'>
                    <span className='lazu-home__stop-mark' aria-hidden='true' />
                    <div>
                      <p className='lazu-home__stop-title'>
                        {t('landing.agents.sessions.stop.title')}
                      </p>
                      <p className='lazu-home__mono lazu-home__session-meta'>
                        {t('landing.agents.sessions.stop.meta')}
                      </p>
                    </div>
                  </div>
                  <span className='lazu-home__mono lazu-home__stop-label'>
                    {t('landing.agents.sessions.stop.label')}
                  </span>
                </div>
              </div>
            </article>
          </div>
        </div>
      </section>

      {/* ---- Protocol & ledger: every panel is in the page, one shows ---- */}
      <section
        className='lazu-home__section lazu-home__section--deck'
        id='deck'
      >
        <div className='lazu-home__wrap lazu-home__stack-28'>
          <div className='lazu-home__head'>
            <div>
              <p className='lazu-home__mono lazu-home__eyebrow'>
                {t('landing.features.eyebrow')}
              </p>
              <h2 className='lazu-home__h2 lazu-home__h2--lg'>
                {t('landing.features.title')}
              </h2>
            </div>
            <span className='lazu-home__mono lazu-home__aside'>
              {t('landing.features.hint')}
            </span>
          </div>

          <div className='lazu-home__deck'>
            <div
              className='lazu-home__deck-tabs'
              role='tablist'
              aria-label={t('landing.features.title')}
            >
              {deckItems.map((item, index) => (
                <button
                  aria-controls={`lazu-home-deck-${index}`}
                  aria-selected={deck === index}
                  className='lazu-home__deck-tab'
                  data-owns-chrome=''
                  id={`lazu-home-deck-tab-${index}`}
                  key={item.tag}
                  onClick={() => setDeck(index)}
                  role='tab'
                  type='button'
                >
                  <span className='lazu-home__mono lazu-home__deck-num'>
                    {String(index + 1).padStart(2, '0')}
                  </span>
                  <span className='lazu-home__deck-title'>{item.title}</span>
                  <span className='lazu-home__deck-sub'>{item.sub}</span>
                </button>
              ))}
            </div>
            {deckItems.map((item, index) => (
              <div
                aria-labelledby={`lazu-home-deck-tab-${index}`}
                className='lazu-home__deck-panel'
                hidden={deck !== index}
                id={`lazu-home-deck-${index}`}
                key={item.tag}
                role='tabpanel'
              >
                <div>
                  <span className='lazu-home__mono lazu-home__deck-tag'>
                    {item.tag}
                  </span>
                  <h3 className='lazu-home__deck-headline'>{item.headline}</h3>
                  <p className='lazu-home__body lazu-home__deck-body'>
                    {item.body}
                  </p>
                </div>
                <pre className='lazu-home__mono lazu-home__code'>
                  {item.code}
                </pre>
                <div className='lazu-home__facts'>
                  {asArray<Fact>(item.facts).map((fact, factIndex) => (
                    <div key={fact.k}>
                      <span className='lazu-home__mono lazu-home__fact-k'>
                        {fact.k}
                      </span>
                      <p
                        className={`lazu-home__fact-v${
                          factIndex === 1 ? ' is-warm' : ''
                        }`}
                      >
                        {fact.v}
                      </p>
                    </div>
                  ))}
                </div>
              </div>
            ))}
          </div>
        </div>
      </section>

      {/* ---- Images and video ---- */}
      <section className='lazu-home__media'>
        <AmbientBackdrop
          alt={t('landing.media.imageAlt')}
          audioSrc={viaductAudio}
          labelOff={t('landing.media.soundOff')}
          labelOn={t('landing.media.soundOn')}
          photo={PHOTOS.viaduct}
          videoMp4={viaductMp4}
          videoWebm={viaductWebm}
        />
        <div className='lazu-home__media-shade' />
        <div className='lazu-home__media-copy'>
          <div className='lazu-home__wrap lazu-home__media-row'>
            <div className='lazu-home__media-text'>
              <span className='lazu-home__mono lazu-home__media-eyebrow'>
                {t('landing.media.eyebrow')}
              </span>
              <h3 className='lazu-home__media-title'>
                {t('landing.media.title')}
              </h3>
              <p className='lazu-home__media-body'>{t('landing.media.body')}</p>
            </div>
            <span className='lazu-home__mono lazu-home__media-endpoint'>
              POST /v1/videos
            </span>
          </div>
        </div>
      </section>
      <section className='lazu-home__media-steps'>
        <div className='lazu-home__wrap lazu-home__media-grid'>
          {mediaSteps.map((step, index) => (
            <div className='lazu-home__media-step' key={step.label}>
              <span className='lazu-home__mono lazu-home__media-step-label'>
                {step.label}
              </span>
              <p
                className={`lazu-home__media-step-value${
                  index === mediaSteps.length - 1 ? ' lazu-home__tone-ok' : ''
                }`}
              >
                {step.value}
              </p>
            </div>
          ))}
        </div>
      </section>

      {/* ---- Works with ---- */}
      <section className='lazu-home__section lazu-home__section--tools'>
        <div className='lazu-home__wrap lazu-home__stack-20'>
          <div className='lazu-home__head'>
            <div>
              <p className='lazu-home__mono lazu-home__eyebrow'>
                {t('landing.ecosystem.eyebrow')}
              </p>
              <h2 className='lazu-home__h2'>{t('landing.ecosystem.title')}</h2>
            </div>
            <a className='lazu-home__mono lazu-home__more' href={docsLink}>
              {t('landing.ecosystem.link')}
            </a>
          </div>
          <div className='lazu-home__tools'>
            {tools.map((tool) => {
              const inner = (
                <>
                  <span className='lazu-home__tool-name'>{tool.name}</span>
                  <span className='lazu-home__mono lazu-home__tool-badge'>
                    {tool.badge}
                  </span>
                </>
              );
              const className = `lazu-home__tool${
                tool.highlight ? ' is-preset' : ''
              }`;
              return tool.slug ? (
                <a
                  className={className}
                  href={integrationHref(tool.slug)}
                  key={tool.name}
                >
                  {inner}
                </a>
              ) : (
                <div className={className} key={tool.name}>
                  {inner}
                </div>
              );
            })}
          </div>
        </div>
      </section>

      {/* ---- Compared with other gateways ---- */}
      <section
        className='lazu-home__section lazu-home__section--compare'
        id='compare'
      >
        <div className='lazu-home__wrap lazu-home__stack-20'>
          <div className='lazu-home__head lazu-home__head--wrap'>
            <div>
              <p className='lazu-home__mono lazu-home__eyebrow'>
                {t('landing.compare.eyebrow')}
              </p>
              <h2 className='lazu-home__h2'>{t('landing.compare.title')}</h2>
            </div>
            <span className='lazu-home__compare-note'>
              {t('landing.compare.note')}
            </span>
          </div>
          <div className='lazu-home__table-box'>
            <table className='lazu-home__table'>
              <thead>
                <tr>
                  {compareHead.map((cell) => (
                    <th key={cell} scope='col'>
                      {cell}
                    </th>
                  ))}
                </tr>
              </thead>
              <tbody>
                {compareRows.map((row, rowIndex) => (
                  <tr className={rowIndex === 0 ? 'is-self' : ''} key={row[0]}>
                    {row.map((cell, cellIndex) =>
                      cellIndex === 0 ? (
                        <th key={cell} scope='row'>
                          {cell}
                        </th>
                      ) : (
                        <td
                          className={
                            cellIndex === row.length - 1
                              ? 'lazu-home__mono'
                              : undefined
                          }
                          key={`${cellIndex}-${cell}`}
                        >
                          {cell}
                        </td>
                      ),
                    )}
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
          <p className='lazu-home__choose'>
            <strong>{t('landing.compare.chooseLabel')}</strong>
            {t('landing.compare.choose')}
          </p>
        </div>
      </section>

      {/* ---- Two ways to run it ---- */}
      <section className='lazu-home__section lazu-home__section--deploy'>
        <div className='lazu-home__wrap lazu-home__pair'>
          <div className='lazu-home__way lazu-home__way--cloud'>
            <div>
              <span className='lazu-home__mono lazu-home__way-tag'>
                {t('landing.deploy.cloud.tag')}
              </span>
              <h3 className='lazu-home__way-title'>
                {t('landing.deploy.cloud.title')}
              </h3>
              <p className='lazu-home__way-body'>
                {t('landing.deploy.cloud.body')}
              </p>
            </div>
            <Link
              className='lazu-home__btn lazu-home__btn--solid lazu-home__btn--sm'
              to='/login'
              viewTransition
            >
              {t('landing.deploy.cloud.cta')}
            </Link>
          </div>
          <div className='lazu-home__way lazu-home__way--self'>
            <div>
              <span className='lazu-home__mono lazu-home__way-tag'>
                {t('landing.deploy.self.tag')}
              </span>
              <h3 className='lazu-home__way-title'>
                {t('landing.deploy.self.title')}
              </h3>
              <p className='lazu-home__way-body'>
                {t('landing.deploy.self.body')}
              </p>
            </div>
            <div className='lazu-home__way-links'>
              <a
                className='lazu-home__btn lazu-home__btn--line lazu-home__btn--sm'
                href={sourceURL}
                rel='noopener noreferrer'
                target='_blank'
              >
                {t('landing.deploy.self.cta')}
              </a>
              <a
                className='lazu-home__way-more'
                href={deploymentDocs}
                rel='noopener noreferrer'
                target='_blank'
              >
                {t('landing.deploy.self.cta2')}
              </a>
            </div>
          </div>
        </div>
      </section>

      {/* ---- FAQ, open ---- */}
      <section className='lazu-home__section lazu-home__section--faq' id='faq'>
        <div className='lazu-home__wrap lazu-home__faq'>
          <div>
            <p className='lazu-home__mono lazu-home__eyebrow'>
              {t('landing.faq.eyebrow')}
            </p>
            <h2 className='lazu-home__h2'>{t('landing.faq.title')}</h2>
            <p className='lazu-home__faq-note'>{t('landing.faq.note')}</p>
          </div>
          <div className='lazu-home__faq-list'>
            {faqs.map((item) => (
              <div className='lazu-home__faq-item' key={item.q}>
                <h3 className='lazu-home__faq-q'>{item.q}</h3>
                <p className='lazu-home__faq-a'>{item.a}</p>
              </div>
            ))}
          </div>
        </div>
      </section>

      {/* ---- Final ---- */}
      <section className='lazu-home__final' id='start'>
        <AmbientBackdrop
          alt={t('landing.final.imageAlt')}
          photo={PHOTOS.mirror}
          videoMp4={mirrorMp4}
          videoWebm={mirrorWebm}
        />
        <div className='lazu-home__final-shade' />
        <div className='lazu-home__final-copy'>
          <div className='lazu-home__wrap lazu-home__final-stack'>
            <h2 className='lazu-home__h2 lazu-home__h2--lg'>
              {t('landing.final.title')}
            </h2>
            <div className='lazu-home__cta-row'>
              <Link
                className='lazu-home__btn lazu-home__btn--solid'
                to='/login'
                viewTransition
              >
                {t('landing.final.ctaPrimary')}
              </Link>
              <a
                className='lazu-home__btn lazu-home__btn--line'
                href={docsLink}
              >
                {t('landing.final.ctaSecondary')}
              </a>
            </div>
          </div>
        </div>
      </section>
    </div>
  );
};

export default LazuLanding;
