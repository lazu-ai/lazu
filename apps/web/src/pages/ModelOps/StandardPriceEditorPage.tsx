import { ArrowLeft, Plus } from 'lucide-react';
import { useEffect, useMemo, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Link, Navigate, useParams } from 'react-router-dom';
import { PlanStatusBadge } from './PlanStatusBadge';
import { formatUsd, laneName, marginOf, type PriceLane } from './pricePlans';
import { ShareInput } from './ShareInput';
import {
  usePriceBookQuery,
  useSaveStandardPrices,
  useStandardPricesQuery,
  type StandardModel,
  type StandardPayload,
  type StandardPrices,
} from './usePricePlans';
import { Button } from '../../components/ui/button';
import ConsolePage from '../../components/ui/console-page';
import { ErrorState } from '../../components/ui/error-state';
import { Input } from '../../components/ui/input';
import { PendingBlock } from '../../components/ui/pending';
import {
  Popover,
  PopoverContent,
  PopoverTrigger,
} from '../../components/ui/popover';
import { StatusDot } from '../../components/ui/status-dot';
import { notify } from '../../components/ui/toast';
import { isRoot } from '../../helpers/utils';
import type { TFunction } from 'i18next';
import './model-ops.css';
import './price-plans.css';

const ns = 'page.console.modelOps.plans';

/* Rates show to two decimals, but one nobody touched goes back exactly as
   it came (132.7434 stays 132.7434): `raw` holds what the server sent. */
type Draft = {
  revision: string;
  exceptions: { model_name: string; ratio: string; raw?: number }[];
  peaks: { hours: string; model_name: string; multiplier: string }[];
  ratio: string;
  raw?: number;
};

const shown = (value: number) => String(Number(value.toFixed(2)));

/** What to send for a rate: the server's own value when it was not edited. */
const sent = (text: string, raw: number | undefined) =>
  raw != null && text.trim() === shown(raw) ? raw : (ratioOf(text) ?? 0);

const draftOf = (data: StandardPrices): Draft => ({
  revision: data.revision,
  exceptions: data.models
    .filter((model) => model.mode === 'own' && model.ratio_pct != null)
    .map((model) => ({
      model_name: model.model_name,
      ratio: shown(model.ratio_pct ?? 0),
      raw: model.ratio_pct ?? undefined,
    })),
  peaks: data.models
    .filter((model) => model.peak_multiplier != null)
    .map((model) => ({
      hours: model.peak_hours_utc ?? '',
      model_name: model.model_name,
      multiplier: String(model.peak_multiplier),
    })),
  ratio: shown(data.ratio_pct),
  raw: data.ratio_pct,
});

const ratioOf = (value: string) => {
  const number = Number(value.trim());
  return value.trim() && Number.isFinite(number) && number > 0 && number <= 1000
    ? number
    : null;
};

const multiplierOf = (value: string) => {
  const number = Number(value.trim());
  return value.trim() && Number.isFinite(number) && number > 0 ? number : null;
};

const problemsOf = (draft: Draft) =>
  ratioOf(draft.ratio) == null ||
  draft.exceptions.some((row) => ratioOf(row.ratio) == null) ||
  draft.peaks.some((row) => multiplierOf(row.multiplier) == null);

const countChanges = (draft: Draft, initial: Draft) => {
  let count = draft.ratio.trim() === initial.ratio.trim() ? 0 : 1;
  const diff = <T extends { model_name: string }>(
    next: T[],
    before: T[],
    same: (a: T, b: T) => boolean,
  ) => {
    const was = new Map(before.map((row) => [row.model_name, row]));
    const now = new Map(next.map((row) => [row.model_name, row]));
    let changed = 0;
    now.forEach((row, name) => {
      const old = was.get(name);
      if (!old || !same(row, old)) changed += 1;
    });
    was.forEach((_, name) => {
      if (!now.has(name)) changed += 1;
    });
    return changed;
  };
  count += diff(
    draft.exceptions,
    initial.exceptions,
    (a, b) => a.ratio.trim() === b.ratio.trim(),
  );
  count += diff(
    draft.peaks,
    initial.peaks,
    (a, b) =>
      a.multiplier.trim() === b.multiplier.trim() &&
      a.hours.trim() === b.hours.trim(),
  );
  return count;
};

const payloadOf = (draft: Draft): StandardPayload => ({
  revision: draft.revision,
  exceptions: draft.exceptions.map((row) => ({
    model_name: row.model_name,
    ratio_pct: sent(row.ratio, row.raw),
  })),
  peaks: draft.peaks.map((row) => ({
    hours_utc: row.hours.trim(),
    model_name: row.model_name,
    multiplier: multiplierOf(row.multiplier) ?? 0,
  })),
  ratio_pct: sent(draft.ratio, draft.raw),
});

/** What a model sells for on this lane under the draft, in its own unit. */
const draftPrice = (model: StandardModel, draft: Draft) => {
  const current =
    model.input_per_mtok ?? model.request_usd ?? model.second_usd ?? null;
  if (model.mode === 'fixed' || model.input_per_mtok == null) return current;
  const official = model.official_input_per_mtok;
  if (official == null) return current;
  const own = draft.exceptions.find(
    (row) => row.model_name === model.model_name,
  );
  const ratio = ratioOf(own ? own.ratio : draft.ratio);
  return ratio == null ? current : (official * ratio) / 100;
};

function AddPicker({
  choices,
  label,
  onPick,
  t,
}: {
  choices: StandardModel[];
  label: string;
  onPick: (model: StandardModel) => void;
  t: TFunction;
}) {
  const [open, setOpen] = useState(false);
  const [query, setQuery] = useState('');
  const shown = choices
    .filter((model) =>
      model.model_name.toLowerCase().includes(query.trim().toLowerCase()),
    )
    .slice(0, 40);
  return (
    <Popover
      open={open}
      onOpenChange={(next) => {
        setOpen(next);
        if (!next) setQuery('');
      }}
    >
      <PopoverTrigger>
        <Button className='pp-card__action' size='sm' variant='ghost'>
          <Plus aria-hidden='true' size={14} />
          {label}
        </Button>
      </PopoverTrigger>
      <PopoverContent align='end' className='pp-picker'>
        <Input
          aria-label={t(`${ns}.edit.modelSearch`, { defaultValue: '搜索模型' })}
          placeholder={t(`${ns}.edit.modelSearch`, {
            defaultValue: '搜索模型',
          })}
          value={query}
          onChange={(event) => setQuery(event.target.value)}
        />
        <div className='pp-picker__list'>
          {shown.length === 0 ? (
            <span className='mo-sub'>
              {t(`${ns}.edit.noneLeft`, { defaultValue: '没有可选的' })}
            </span>
          ) : (
            shown.map((model) => (
              <Button
                className='pp-picker__option'
                key={model.model_name}
                size='sm'
                variant='ghost'
                onClick={() => {
                  onPick(model);
                  setOpen(false);
                  setQuery('');
                }}
              >
                <span className='pp-mono'>{model.model_name}</span>
                <small>{model.vendor_name}</small>
              </Button>
            ))
          )}
        </div>
      </PopoverContent>
    </Popover>
  );
}

/** 标准价 · one lane: the share of the official price every model follows,
 *  the models priced on their own, and peak surcharges. One save writes all
 *  three. */
export default function StandardPriceEditorPage() {
  const { t } = useTranslation();
  const root = isRoot();
  const params = useParams();
  const lane: PriceLane | null =
    params.lane === 'stable' || params.lane === 'agent' ? params.lane : null;
  const prices = useStandardPricesQuery(lane ?? 'stable', root && lane != null);
  const book = usePriceBookQuery(root);
  const save = useSaveStandardPrices(lane ?? 'stable');
  const empty: Draft = { revision: '', exceptions: [], peaks: [], ratio: '' };
  const [draft, setDraft] = useState<Draft>(empty);
  const [initial, setInitial] = useState<Draft>(empty);
  const [showProblems, setShowProblems] = useState(false);

  useEffect(() => {
    if (!prices.data) return;
    const next = draftOf(prices.data);
    setDraft(next);
    setInitial(next);
  }, [prices.data]);

  const models = useMemo(() => prices.data?.models ?? [], [prices.data]);
  const byName = useMemo(
    () => new Map(models.map((model) => [model.model_name, model])),
    [models],
  );
  const costs = useMemo(
    () =>
      new Map(
        (book.data ?? []).map((row) => [
          row.model_name,
          lane ? (row.lanes[lane]?.cost ?? null) : null,
        ]),
      ),
    [book.data, lane],
  );

  if (!root) return <Navigate replace to='/console' />;
  if (!lane) return <Navigate replace to='/console/model-ops/discounts' />;

  const changes = countChanges(draft, initial);
  const invalid = problemsOf(draft);
  const patch = (next: Partial<Draft>) =>
    setDraft((current) => ({ ...current, ...next }));

  const submit = () => {
    if (invalid) {
      setShowProblems(true);
      return;
    }
    save.mutate(payloadOf(draft), {
      onSuccess: () =>
        notify.success(t('common.saved', { defaultValue: '已保存' })),
    });
  };

  const excepted = new Set(draft.exceptions.map((row) => row.model_name));
  const peaked = new Set(draft.peaks.map((row) => row.model_name));
  const vendorOf = (name: string) => byName.get(name)?.vendor_name ?? '';

  // The preview leads with the models this page changes from the default.
  const previewModels = [
    ...draft.exceptions.map((row) => row.model_name),
    ...draft.peaks.map((row) => row.model_name),
    ...models.map((model) => model.model_name),
  ]
    .filter((name, index, all) => all.indexOf(name) === index)
    .map((name) => byName.get(name))
    .filter((model): model is StandardModel => Boolean(model))
    .filter((model) => model.input_per_mtok != null);
  // A model priced under cost leads, then the ones this page changes.
  const lossOf = (model: StandardModel) =>
    Math.min(
      marginOf(draftPrice(model, draft), costs.get(model.model_name) ?? null) ??
        0,
      0,
    );
  const previewRows = previewModels
    .map((model, index) => ({ index, loss: lossOf(model), model }))
    .sort((a, b) => a.loss - b.loss || a.index - b.index)
    .slice(0, 6)
    .map(({ model }) => model);
  const hiddenCount = models.length - previewRows.length;

  const title = laneName(t, lane);
  const flag = (bad: boolean) => showProblems && bad;

  return (
    <ConsolePage
      appearance='review'
      className='model-ops-page--compact pp-editor'
      title={
        <span className='pp-title'>
          {title}
          <PlanStatusBadge status='live' t={t} />
        </span>
      }
      description={
        <Link className='pp-back' to='/console/model-ops/discounts'>
          <ArrowLeft aria-hidden='true' size={14} />
          {t(`${ns}.navLabel`, { defaultValue: '折扣' })}
        </Link>
      }
    >
      {prices.isError ? (
        <ErrorState
          title={t(`${ns}.edit.loadFailed`, { defaultValue: '方案加载失败' })}
          action={
            <Button variant='ghost' onClick={() => prices.refetch()}>
              {t('common.retry', { defaultValue: '重试' })}
            </Button>
          }
        />
      ) : prices.isPending ? (
        <div className='pp-grid'>
          <div className='pp-col'>
            <PendingBlock height={180} />
            <PendingBlock height={220} />
          </div>
          <div className='pp-col'>
            <PendingBlock height={260} />
          </div>
        </div>
      ) : (
        <div className='pp-grid pp-grid--standard'>
          <div className='pp-col'>
            <section className='pp-card pp-basics'>
              <div className='pp-field'>
                <span>{t(`${ns}.edit.name`, { defaultValue: '名称' })}</span>
                <span className='pp-static'>{title}</span>
              </div>
              <div className='pp-field'>
                <span>{t(`${ns}.col.who`, { defaultValue: '给谁' })}</span>
                <span className='pp-static'>
                  {t(`${ns}.everyone`, { defaultValue: '所有用户' })}
                </span>
              </div>
              <div className='pp-field'>
                <span>
                  {t(`${ns}.edit.lanes`, { defaultValue: '适用线路' })}
                </span>
                <span className='pp-static'>
                  {lane === 'stable'
                    ? t(`${ns}.lanes.stable`, { defaultValue: '仅稳定' })
                    : t(`${ns}.lanes.agent`, { defaultValue: '仅 Agent 专线' })}
                </span>
              </div>
              <div className='pp-field'>
                <span>
                  {t(`${ns}.edit.defaultPct`, { defaultValue: '全场默认' })}
                </span>
                <ShareInput
                  invalid={flag(ratioOf(draft.ratio) == null)}
                  label={t(`${ns}.edit.defaultPct`, {
                    defaultValue: '全场默认',
                  })}
                  size='md'
                  suffix={t(`${ns}.edit.ofOfficial`, {
                    defaultValue: '% 官方价',
                  })}
                  value={draft.ratio}
                  onChange={(ratio) => patch({ ratio })}
                />
              </div>
            </section>

            <section className='pp-card pp-rules'>
              <div className='pp-card__head'>
                <b>
                  {t(`${ns}.edit.modelRules`, { defaultValue: '模型例外' })}
                </b>
                <AddPicker
                  choices={models.filter(
                    (model) =>
                      model.mode !== 'fixed' &&
                      model.input_per_mtok != null &&
                      !excepted.has(model.model_name),
                  )}
                  label={t(`${ns}.edit.addModel`, { defaultValue: '添加例外' })}
                  t={t}
                  onPick={(model) =>
                    patch({
                      exceptions: [
                        ...draft.exceptions,
                        { model_name: model.model_name, ratio: draft.ratio },
                      ],
                    })
                  }
                />
              </div>
              {draft.exceptions.length ? (
                draft.exceptions.map((row, index) => (
                  <div className='pp-rule' key={row.model_name}>
                    <span className='pp-mono'>{row.model_name}</span>
                    <span className='pp-rule__end'>
                      <ShareInput
                        invalid={flag(ratioOf(row.ratio) == null)}
                        label={row.model_name}
                        suffix='%'
                        value={row.ratio}
                        onChange={(ratio) =>
                          patch({
                            exceptions: draft.exceptions.map((item, i) =>
                              i === index ? { ...item, ratio } : item,
                            ),
                          })
                        }
                      />
                    </span>
                    <span className='mo-sub'>{vendorOf(row.model_name)}</span>
                    <Button
                      size='xs'
                      variant='ghost'
                      onClick={() =>
                        patch({
                          exceptions: draft.exceptions.filter(
                            (_, i) => i !== index,
                          ),
                        })
                      }
                    >
                      {t(`${ns}.edit.remove`, { defaultValue: '删除' })}
                    </Button>
                  </div>
                ))
              ) : (
                <div className='pp-none'>
                  {t(`${ns}.edit.none`, { defaultValue: '暂无' })}
                </div>
              )}
            </section>

            <section className='pp-card pp-rules'>
              <div className='pp-card__head'>
                <b>{t(`${ns}.edit.peaks`, { defaultValue: '峰时' })}</b>
                <AddPicker
                  choices={models.filter(
                    (model) => !peaked.has(model.model_name),
                  )}
                  label={t(`${ns}.edit.addPeak`, { defaultValue: '添加峰时' })}
                  t={t}
                  onPick={(model) =>
                    patch({
                      peaks: [
                        ...draft.peaks,
                        {
                          hours: '',
                          model_name: model.model_name,
                          multiplier: '2',
                        },
                      ],
                    })
                  }
                />
              </div>
              {draft.peaks.length ? (
                draft.peaks.map((row, index) => {
                  const update = (next: Partial<Draft['peaks'][number]>) =>
                    patch({
                      peaks: draft.peaks.map((item, i) =>
                        i === index ? { ...item, ...next } : item,
                      ),
                    });
                  return (
                    <div className='pp-rule pp-rule--peak' key={row.model_name}>
                      <span className='pp-mono'>{row.model_name}</span>
                      <span className='pp-peak-hours'>
                        {byName.get(row.model_name)?.peak_calendar ? (
                          <span className='pp-chip'>
                            {t(`${ns}.edit.workdays`, {
                              defaultValue: '工作日',
                            })}
                          </span>
                        ) : null}
                        <Input
                          aria-label={t(`${ns}.edit.peakHours`, {
                            defaultValue: '高峰 UTC',
                          })}
                          className='pp-mono'
                          placeholder='1-4,6-10'
                          value={row.hours}
                          onChange={(event) =>
                            update({ hours: event.target.value })
                          }
                        />
                        <small>UTC</small>
                      </span>
                      <span className='pp-rule__end'>
                        <ShareInput
                          invalid={flag(multiplierOf(row.multiplier) == null)}
                          label={row.model_name}
                          size='xs'
                          suffix='×'
                          value={row.multiplier}
                          onChange={(multiplier) => update({ multiplier })}
                        />
                      </span>
                      <span className='mo-sub'>{vendorOf(row.model_name)}</span>
                      <Button
                        size='xs'
                        variant='ghost'
                        onClick={() =>
                          patch({
                            peaks: draft.peaks.filter((_, i) => i !== index),
                          })
                        }
                      >
                        {t(`${ns}.edit.remove`, { defaultValue: '删除' })}
                      </Button>
                    </div>
                  );
                })
              ) : (
                <div className='pp-none'>
                  {t(`${ns}.edit.none`, { defaultValue: '暂无' })}
                </div>
              )}
            </section>

            <div className='pp-savebar'>
              <span className='mo-sub'>
                {changes
                  ? t(`${ns}.edit.changes`, {
                      count: changes,
                      defaultValue: '{{count}} 处改动',
                    })
                  : t(`${ns}.edit.noChanges`, { defaultValue: '没有改动' })}
              </span>
              <Button
                disabled={!changes || save.isPending}
                variant='secondary'
                onClick={() => {
                  setDraft(initial);
                  setShowProblems(false);
                }}
              >
                {t(`${ns}.edit.revert`, { defaultValue: '撤销' })}
              </Button>
              <Button
                disabled={!changes}
                loading={save.isPending}
                variant='primary'
                onClick={submit}
              >
                {t(`${ns}.edit.save`, { defaultValue: '保存' })}
              </Button>
            </div>
          </div>

          <div className='pp-col'>
            <section className='pp-card pp-preview'>
              <div className='pp-card__head'>
                <b>
                  {t(`${ns}.preview.title`, {
                    defaultValue: '预览 · 输入 /1M',
                  })}
                </b>
              </div>
              <div className='pp-prow pp-prow--4 pp-prow--head'>
                <span>
                  {t(`${ns}.preview.model`, { defaultValue: '模型' })}
                </span>
                <span>
                  {t(`${ns}.preview.official`, { defaultValue: '官方' })}
                </span>
                <span>
                  {t(`${ns}.preview.standard`, { defaultValue: '标准价' })}
                </span>
                <span>
                  {t(`${ns}.preview.margin`, { defaultValue: '毛利' })}
                </span>
              </div>
              {previewRows.map((model) => {
                const price = draftPrice(model, draft);
                const official = model.official_input_per_mtok;
                const margin = marginOf(
                  price,
                  costs.get(model.model_name) ?? null,
                );
                return (
                  <div className='pp-prow pp-prow--4' key={model.model_name}>
                    <span className='pp-prow__model'>
                      <span className='pp-mono'>{model.model_name}</span>
                      <small>
                        {price != null && official
                          ? `${Math.round((price / official) * 100)}%`
                          : ''}
                      </small>
                    </span>
                    <span className='pp-mono pp-prow__official'>
                      {formatUsd(official)}
                    </span>
                    <b className='pp-mono'>{formatUsd(price)}</b>
                    <span className='pp-mono'>
                      {margin == null ? (
                        '—'
                      ) : margin < 0 ? (
                        <StatusDot tone='warning'>
                          {Math.round(margin * 100)}%
                        </StatusDot>
                      ) : (
                        `${Math.round(margin * 100)}%`
                      )}
                    </span>
                  </div>
                );
              })}
              {hiddenCount > 0 ? (
                <div className='pp-none'>
                  {t(`${ns}.preview.more`, {
                    count: hiddenCount,
                    defaultValue: '另有 {{count}} 个模型',
                  })}
                </div>
              ) : null}
            </section>
          </div>
        </div>
      )}
    </ConsolePage>
  );
}
