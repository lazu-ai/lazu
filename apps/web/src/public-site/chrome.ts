// Behaviour for the static copy of the public chrome and the API-rendered
// pages around it. The React header/footer own these controls on the SPA;
// here the same markup (data-chrome hooks) is wired without React.

const THEME_KEY = 'lazu.theme';
const LEGACY_THEME_KEY = 'theme-mode';
const DOCS_THEME_KEY = 'vocs.theme';

const applyTheme = (theme: 'light' | 'dark') => {
  document.documentElement.classList.toggle('dark', theme === 'dark');
  document.body.setAttribute('theme-mode', theme);
  const themeColor = document.querySelector<HTMLMetaElement>(
    'meta[name="theme-color"]',
  );
  if (themeColor) {
    themeColor.content = theme === 'dark' ? '#0a0a0b' : '#ffffff';
  }
};

const currentTheme = (): 'light' | 'dark' =>
  document.documentElement.classList.contains('dark') ? 'dark' : 'light';

const closeOnOutside = (
  trigger: HTMLElement,
  panel: HTMLElement,
  close: () => void,
) => {
  document.addEventListener('mousedown', (event) => {
    if (panel.hidden) return;
    const target = event.target as Node;
    if (!panel.contains(target) && !trigger.contains(target)) close();
  });
  document.addEventListener('keydown', (event) => {
    if (event.key === 'Escape' && !panel.hidden) close();
  });
};

const wireThemeButtons = () => {
  document
    .querySelectorAll<HTMLButtonElement>('[data-chrome="theme"]')
    .forEach((button) => {
      button.addEventListener('click', () => {
        const next = currentTheme() === 'dark' ? 'light' : 'dark';
        try {
          localStorage.setItem(THEME_KEY, next);
          localStorage.setItem(LEGACY_THEME_KEY, next);
          localStorage.setItem(DOCS_THEME_KEY, next);
        } catch {
          // Storage can be blocked; the theme still applies to this page.
        }
        applyTheme(next);
      });
    });
};

// The page's own hreflang alternates, by locale: the exact translation of
// this page where one exists (a page may have only two).
const alternates = () => {
  const map = new Map<string, string>();
  document
    .querySelectorAll<HTMLLinkElement>('link[rel="alternate"][hreflang]')
    .forEach((link) => {
      const lang = link.hreflang;
      if (!lang || lang === 'x-default') return;
      try {
        // The site's own pages: keep the path, whatever host it was
        // written with (always the canonical https://lazu.ai).
        const url = new URL(link.href, window.location.href);
        map.set(lang, url.pathname + url.search);
      } catch {
        // A malformed alternate is simply not offered.
      }
    });
  return map;
};

const wireLanguageMenu = () => {
  const trigger = document.querySelector<HTMLButtonElement>(
    '[data-chrome="lang"]',
  );
  const menu = trigger?.parentElement?.querySelector<HTMLElement>(
    '.lazu-landing__lang-menu',
  );
  if (!trigger || !menu) return;
  const setOpen = (open: boolean) => {
    menu.hidden = !open;
    trigger.setAttribute('aria-expanded', String(open));
  };
  trigger.addEventListener('click', () => setOpen(menu.hidden));
  closeOnOutside(trigger, menu, () => setOpen(false));
  // The static header links each language to its section root, which always
  // exists; point each at this page's translation when the page has one.
  const translations = alternates();
  menu.querySelectorAll<HTMLAnchorElement>('a[data-lang]').forEach((item) => {
    const locale = item.dataset.lang || 'en';
    const translation = translations.get(locale);
    if (translation) item.href = translation;
    item.addEventListener('click', () => {
      // Unprefixed pages follow the stored preference, so store the choice
      // before the link is followed or /faq would open in the old language.
      try {
        localStorage.setItem('i18nextLng', locale);
      } catch {
        // The URL prefix carries the language regardless.
      }
    });
  });
};

// Signed-in visitors get the way back to the console instead of sign-in.
const wireAccountActions = () => {
  let signedIn = false;
  try {
    const user = JSON.parse(localStorage.getItem('user') || 'null');
    signedIn = Boolean(user && typeof user === 'object');
  } catch {
    signedIn = false;
  }
  if (!signedIn) return;
  document
    .querySelectorAll<HTMLElement>('[data-chrome-account]')
    .forEach((element) => {
      element.hidden = element.dataset.chromeAccount !== 'member';
    });
};

const wireMenu = () => {
  const trigger = document.querySelector<HTMLButtonElement>(
    '[data-chrome="menu"]',
  );
  const panel = document.getElementById('lazu-public-menu');
  if (!trigger || !panel) return;
  const setOpen = (open: boolean) => {
    panel.hidden = !open;
    trigger.setAttribute('aria-expanded', String(open));
  };
  trigger.addEventListener('click', () => setOpen(panel.hidden));
  closeOnOutside(trigger, panel, () => setOpen(false));
};

const flashLabel = (button: HTMLElement) => {
  const label = button.dataset.copiedLabel;
  if (!label) return;
  // An icon-only button keeps its icon and says it in its tooltip instead.
  if (!button.textContent?.trim()) {
    const title = button.title;
    button.dataset.copied = 'true';
    button.title = label;
    window.setTimeout(() => {
      delete button.dataset.copied;
      button.title = title;
    }, 1600);
    return;
  }
  const target =
    button.querySelector<HTMLElement>('b') || (button as HTMLElement);
  const original = target.textContent;
  target.textContent = label;
  window.setTimeout(() => {
    target.textContent = original;
  }, 1600);
};

// data-copy="text", data-copy-from="element id" (its text), or
// data-copy-url="/path.md" (the fetched body).
const wireCopyButtons = () => {
  document
    .querySelectorAll<HTMLElement>(
      '[data-copy], [data-copy-from], [data-copy-url]',
    )
    .forEach((button) => {
      button.addEventListener('click', async () => {
        let source: string | null | undefined = button.dataset.copy;
        if (button.dataset.copyFrom) {
          source = document.getElementById(
            button.dataset.copyFrom,
          )?.textContent;
        } else if (button.dataset.copyUrl) {
          try {
            const response = await fetch(button.dataset.copyUrl);
            source = response.ok ? await response.text() : null;
          } catch {
            source = null;
          }
        }
        if (!source) return;
        try {
          await navigator.clipboard.writeText(source);
          flashLabel(button);
        } catch {
          // Clipboard access denied: nothing to undo.
        }
      });
    });
};

// Code samples: one tab list per [data-tabs] group, panels by data-panel.
const wireTabs = () => {
  document.querySelectorAll<HTMLElement>('[data-tabs]').forEach((group) => {
    const tabs = group.querySelectorAll<HTMLButtonElement>('[role="tab"]');
    const panels = group.querySelectorAll<HTMLElement>('[role="tabpanel"]');
    tabs.forEach((tab) => {
      tab.addEventListener('click', () => {
        tabs.forEach((other) =>
          other.setAttribute('aria-selected', String(other === tab)),
        );
        panels.forEach((panel) => {
          panel.hidden = panel.id !== tab.getAttribute('aria-controls');
        });
      });
    });
  });
};

// Catalog: the server renders every model twice (table rows and list
// items); this filters both by search, tab, facets and vendor, sorts them,
// and switches the lane and the view. Nothing here fetches.
const wireCatalogFilter = () => {
  const root = document.querySelector<HTMLElement>('[data-catalog]');
  if (!root) return;
  const input = root.querySelector<HTMLInputElement>('[data-catalog-search]');
  const sortSelect = root.querySelector<HTMLSelectElement>(
    '[data-catalog-sort]',
  );
  const empty = root.querySelector<HTMLElement>('[data-catalog-empty]');
  const tabs = root.querySelectorAll<HTMLButtonElement>('[data-kind-tab]');
  const vendors =
    root.querySelectorAll<HTMLButtonElement>('[data-vendor-chip]');
  const checks = root.querySelectorAll<HTMLInputElement>('[data-facet-value]');
  let kind = '';
  let vendor = '';

  const pressed = (
    buttons: NodeListOf<HTMLButtonElement>,
    active: HTMLButtonElement | null,
    attribute = 'aria-pressed',
  ) =>
    buttons.forEach((button) =>
      button.setAttribute(attribute, String(button === active)),
    );

  const selectedFacets = () => {
    const facets = new Map<string, string[]>();
    checks.forEach((check) => {
      if (!check.checked) return;
      const key = check.closest<HTMLElement>('[data-facet]')?.dataset.facet;
      if (!key) return;
      facets.set(key, [...(facets.get(key) || []), check.dataset.facetValue!]);
    });
    return facets;
  };

  const sortValue = (row: HTMLElement, key: string) => {
    const lane = root.dataset.lane || 'agent';
    const raw =
      key === 'newest'
        ? row.dataset.sNewest
        : row.getAttribute(`data-s-${key}-${lane}`);
    const value = Number(raw);
    return Number.isFinite(value) && value >= 0 ? value : null;
  };

  const sort = () => {
    const key = sortSelect?.value || 'newest';
    // Lower is better for price and first-token time.
    const ascending = key === 'price' || key === 'ttft';
    root.querySelectorAll<HTMLElement>('[data-rows]').forEach((container) => {
      const rows = [
        ...container.querySelectorAll<HTMLElement>(':scope > [data-model-row]'),
      ];
      rows.sort((a, b) => {
        const left = sortValue(a, key);
        const right = sortValue(b, key);
        if (left === null) return right === null ? 0 : 1;
        if (right === null) return -1;
        return ascending ? left - right : right - left;
      });
      rows.forEach((row) => container.appendChild(row));
    });
  };

  const apply = () => {
    const query = (input?.value || '').trim().toLowerCase();
    const facets = selectedFacets();
    let shown = 0;
    root.querySelectorAll<HTMLElement>('[data-model-row]').forEach((row) => {
      let match =
        (!kind || row.dataset.kind === kind) &&
        (!vendor || row.dataset.vendor === vendor) &&
        (!query || (row.dataset.search || '').includes(query));
      facets.forEach((values, key) => {
        const field = ['in', 'out', 'tier'].includes(key)
          ? `${key}-${root.dataset.lane}`
          : key;
        const have = (row.getAttribute(`data-f-${field}`) || '').split(' ');
        if (!values.some((value) => have.includes(value))) match = false;
      });
      row.hidden = !match;
      if (match && row.tagName === 'TR') shown += 1;
    });
    if (empty) empty.hidden = shown > 0;
  };

  input?.addEventListener('input', apply);
  checks.forEach((check) => check.addEventListener('change', apply));
  sortSelect?.addEventListener('change', sort);
  tabs.forEach((tab) =>
    tab.addEventListener('click', () => {
      kind = tab.dataset.kindTab || '';
      pressed(tabs, tab, 'aria-selected');
      apply();
    }),
  );
  vendors.forEach((chip) =>
    chip.addEventListener('click', () => {
      vendor =
        vendor === chip.dataset.vendorChip ? '' : chip.dataset.vendorChip || '';
      pressed(vendors, vendor ? chip : null);
      apply();
    }),
  );
  const toggles = (attribute: string, apply: (value: string) => void) => {
    const buttons = root.querySelectorAll<HTMLButtonElement>(`[${attribute}]`);
    buttons.forEach((button) =>
      button.addEventListener('click', () => {
        pressed(buttons, button);
        apply(button.getAttribute(attribute) || '');
      }),
    );
  };
  toggles('data-lane-toggle', (lane) => {
    root.dataset.lane = lane;
    apply();
    sort();
  });
  toggles('data-view-toggle', (view) => {
    root.dataset.view = view;
  });
  root
    .querySelector<HTMLButtonElement>('[data-catalog-reset]')
    ?.addEventListener('click', () => {
      kind = vendor = '';
      if (input) input.value = '';
      pressed(vendors, null);
      pressed(tabs, root.querySelector('[data-kind-tab=""]'), 'aria-selected');
      checks.forEach((check) => {
        check.checked = false;
      });
      apply();
    });
};

// Model page: switch the first-token chart between P50 and P95.
const wirePerfToggle = () => {
  document.querySelectorAll<HTMLElement>('[data-perf]').forEach((section) => {
    const buttons =
      section.querySelectorAll<HTMLButtonElement>('[data-perf-toggle]');
    buttons.forEach((button) =>
      button.addEventListener('click', () => {
        section.dataset.perf = button.dataset.perfToggle || 'p50';
        buttons.forEach((other) =>
          other.setAttribute('aria-pressed', String(other === button)),
        );
      }),
    );
  });
};

// Model page: the section list beside the content marks the section being
// read. The last section counts once the page is scrolled to the bottom.
const wireSectionNav = () => {
  const nav = document.querySelector<HTMLElement>('[data-section-nav]');
  if (!nav) return;
  const links = [...nav.querySelectorAll<HTMLAnchorElement>('a[href^="#"]')];
  const sections = links
    .map((link) => document.getElementById(link.hash.slice(1)))
    .filter((section): section is HTMLElement => Boolean(section));
  if (!sections.length) return;
  // On a tall window the last sections share one screen and the page cannot
  // scroll any of them to the top: a followed link stays marked until the
  // reader scrolls on their own.
  let pinned = '';
  const mark = () => {
    // Just below where a section lands when its link is followed, so a short
    // section still gets its turn.
    const line =
      (parseFloat(getComputedStyle(sections[0]).scrollMarginTop) || 0) + 40;
    const atBottom =
      window.innerHeight + window.scrollY >=
      document.documentElement.scrollHeight - 2;
    let current = sections[0];
    const chosen =
      pinned && sections.find((section) => `#${section.id}` === pinned);
    if (chosen) {
      current = chosen;
    } else if (atBottom) {
      current = sections[sections.length - 1];
    } else {
      for (const section of sections) {
        if (section.getBoundingClientRect().top <= line) current = section;
      }
    }
    links.forEach((link) => {
      if (link.hash === `#${current.id}`) {
        link.setAttribute('aria-current', 'location');
      } else {
        link.removeAttribute('aria-current');
      }
    });
  };
  links.forEach((link) =>
    link.addEventListener('click', () => {
      pinned = link.hash;
      mark();
    }),
  );
  const unpin = () => {
    pinned = '';
  };
  for (const type of ['wheel', 'touchstart', 'keydown'] as const) {
    window.addEventListener(type, unpin, { passive: true });
  }
  window.addEventListener('scroll', mark, { passive: true });
  window.addEventListener('resize', mark);
  mark();
};

export const mountPublicChrome = () => {
  const start = () => {
    wireThemeButtons();
    wireLanguageMenu();
    wireAccountActions();
    wireMenu();
    wireCopyButtons();
    wireTabs();
    wireCatalogFilter();
    wirePerfToggle();
    wireSectionNav();
  };
  if (document.readyState === 'loading') {
    document.addEventListener('DOMContentLoaded', start, { once: true });
  } else {
    start();
  }
};
