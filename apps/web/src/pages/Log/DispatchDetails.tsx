import { useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Button } from '../../components/ui/button';
import { API } from '../../helpers/api';
import { isRoot } from '../../helpers/utils';
import type { TFunction } from 'i18next';

type Body = {
  side: string;
  send: number;
  status?: number;
  bytes: number;
  observed_bytes: number;
  observed_sha256?: string;
  mime?: string;
  file_id?: string;
  width?: number;
  height?: number;
  expires_at?: number;
  input_files?: number;
  representation?: string;
  sha256: string;
  complete: boolean;
  reason?: string;
};
type Manifest = {
  state: string;
  part?: number;
  parts?: number[];
  bodies?: Body[];
  reason?: string;
};

type Dispatch = {
  sequence: number;
  channel_id: number;
  protocol?: string;
  dialect?: string;
  model: string;
  planned_stream: boolean;
  format?: string;
  received?: string;
  http_status?: number;
  client_status?: number;
  delivery?: string;
  error_code?: string;
  body_written: boolean;
  canceled?: boolean;
  retry_reason?: string;
  shadow?: string;
  input_tokens?: number;
  output_tokens?: number;
  usage_source?: { input: string; output: string };
  cost_state: string;
  cost_usd?: number;
  debit_usd?: number;
  refund_usd?: number;
  route_us?: number;
  capacity_us?: number;
  connect_us?: number;
  reused?: boolean;
  first_byte_us?: number;
  first_output_ms?: number;
  first_reasoning_ms?: number;
  first_answer_ms?: number;
  last_answer_ms?: number;
  last_output_ms?: number;
  max_stall_ms?: number;
  assembly_us?: number;
  write_us?: number;
  complete_ms?: number;
};

const words = (t: TFunction): Record<string, string> => ({
  dispatches: t('page.console.log.d.dispatches'),
  route: t('page.console.log.d.route'),
  capacity: t('page.console.log.d.capacity'),
  connect: t('page.console.log.d.connect'),
  reuse: t('page.console.log.d.reuse'),
  firstByte: t('page.console.log.d.firstByte'),
  firstOutput: t('page.console.log.d.firstOutput'),
  reasoningStart: t('page.console.log.d.reasoningStart'),
  answerStart: t('page.console.log.d.answerStart'),
  answerEnd: t('page.console.log.d.answerEnd'),
  stall: t('page.console.log.d.stall'),
  assembly: t('page.console.log.d.assembly'),
  write: t('page.console.log.d.write'),
  lastOutput: t('page.console.log.d.lastOutput'),
  elapsed: t('page.console.log.d.elapsed'),
  planned: t('page.console.log.d.planned'),
  actual: t('page.console.log.d.actual'),
  observedUsage: t('page.console.log.d.observedUsage'),
  purchase: t('page.console.log.d.purchase'),
  debit: t('page.console.log.d.providerDebit'),
  credit: t('page.console.log.d.providerRefund'),
  netPurchase: t('page.console.log.d.netPurchase'),
  deliveryState: t('page.console.log.d.deliveryState'),
  retryReason: t('page.console.log.d.retryReason'),
  archive: t('page.console.log.d.archive'),
  archiveInfo: t('page.console.log.d.archiveInfo'),
  download: t('page.console.log.d.download'),
  mediaMetadata: t('page.console.log.d.mediaMetadata'),
  previewImages: t('page.console.log.d.previewImages'),
  hideImages: t('page.console.log.d.hideImages'),
  noImages: t('page.console.log.d.noImages'),
  expiresAt: t('page.console.log.d.expiresAt'),
  inputFiles: t('page.console.log.d.inputFiles'),
  exportCapture: t('page.console.log.d.exportCapture'),
  part: t('page.console.log.d.part'),
  unavailable: t('page.console.log.d.unavailable'),
  disabled: t('page.console.log.d.disabled'),
  queued: t('page.console.log.d.queued'),
  verified: t('page.console.log.d.verified'),
  deleted: t('page.console.log.d.deleted'),
  missing: t('page.console.log.d.missing'),
  excluded: t('page.console.log.d.excluded'),
  local: t('page.console.log.d.local'),
  client_request: t('page.console.log.d.client_request'),
  client_response: t('page.console.log.d.client_response'),
  upstream_request: t('page.console.log.d.upstream_request'),
  upstream_response: t('page.console.log.d.upstream_response'),
  artifact: t('page.console.log.d.artifact'),
  folded_json: t('page.console.log.d.folded_json'),
  fault_fragment: t('page.console.log.d.fault_fragment'),
  incomplete: t('page.console.log.d.incomplete'),
  written: t('page.console.log.d.written'),
  interrupted: t('page.console.log.d.interrupted'),
  write_failed: t('page.console.log.d.write_failed'),
  unknown: t('page.console.log.d.unknown'),
  pending: t('page.console.log.d.pending'),
  rejected: t('page.console.log.d.rejected'),
  reported: t('page.console.log.d.reported'),
  provider: t('page.console.log.d.providerUsage'),
  local_estimate: t('page.console.log.d.local_estimate'),
  unavailableUsage: t('page.console.log.d.noUsage'),
  canceled: t('page.console.log.d.canceled'),
  requestBody: t('page.console.log.d.requestBody'),
  sent: t('page.console.log.d.sent'),
  shadow: t('page.console.log.d.shadow'),
  estimated: t('page.console.log.d.estimated'),
});

const ms = (value?: number) =>
  value == null
    ? undefined
    : value < 100
      ? `${Math.round(value)}ms`
      : `${(value / 1000).toFixed(2)}s`;
const us = (value?: number) =>
  value == null ? undefined : value < 1000 ? `${value}μs` : ms(value / 1000);
const usd = (value?: number) =>
  value == null
    ? undefined
    : '$' + value.toFixed(8).replace(/0+$/, '').replace(/\.$/, '');
type Pair = [string, string | undefined];

function Send({
  send: s,
  t,
  labels,
}: {
  send: Dispatch;
  t: TFunction;
  labels: Record<string, string>;
}) {
  const usage = s.usage_source;
  const translate = (name?: string) =>
    name === 'unavailable'
      ? labels.unavailableUsage
      : name
        ? (labels[name] ?? name)
        : labels.unknown;
  const cost = usd(s.cost_usd);
  const facts: Pair[] = [
    [
      labels.planned,
      s.planned_stream ? 'SSE' : t('page.console.log.d.nonStream'),
    ],
    [labels.actual, s.format?.toUpperCase() || s.received],
    [labels.requestBody, s.body_written ? labels.sent : labels.unknown],
    [
      labels.deliveryState,
      [s.client_status, s.canceled ? labels.canceled : translate(s.delivery)]
        .filter(Boolean)
        .join(' · '),
    ],
    [
      labels.observedUsage,
      usage?.input && usage.input === usage.output
        ? `${s.input_tokens ?? 0} → ${s.output_tokens ?? 0} · ${translate(usage.input)}`
        : usage
          ? `${s.input_tokens ?? 0} (${translate(usage.input)}) → ${s.output_tokens ?? 0} (${translate(usage.output)})`
          : labels.noUsage,
    ],
    [
      s.debit_usd == null ? labels.purchase : labels.netPurchase,
      [translate(s.cost_state), cost].filter(Boolean).join(' · '),
    ],
    [labels.debit, usd(s.debit_usd)],
    [labels.credit, usd(s.refund_usd)],
    [labels.retryReason, s.retry_reason],
    [labels.shadow, s.shadow],
    [labels.route, us(s.route_us)],
    [labels.capacity, us(s.capacity_us)],
    [labels.connect, s.reused ? labels.reuse : us(s.connect_us)],
    [labels.firstByte, us(s.first_byte_us)],
    [labels.firstOutput, ms(s.first_output_ms)],
    [labels.reasoningStart, ms(s.first_reasoning_ms)],
    [labels.answerStart, ms(s.first_answer_ms)],
    [labels.answerEnd, ms(s.last_answer_ms)],
    [labels.lastOutput, ms(s.last_output_ms)],
    [labels.stall, ms(s.max_stall_ms)],
    [labels.assembly, us(s.assembly_us)],
    [labels.write, us(s.write_us)],
    [labels.elapsed, ms(s.complete_ms)],
  ];
  return (
    <section className='flex min-w-0 flex-col gap-2'>
      <h5 className='logv2-d__v font-medium'>
        {[
          `#${s.sequence}`,
          t('page.console.log.d.channelN', { id: s.channel_id }),
          s.model,
          [s.protocol, s.dialect].filter(Boolean).join('/'),
          s.http_status,
          s.error_code,
        ]
          .filter(Boolean)
          .join(' · ')}
      </h5>
      <dl className='grid min-w-0 grid-cols-2 gap-x-4 gap-y-2 md:grid-cols-3 xl:grid-cols-4'>
        {facts.map(([label, value]) =>
          value ? (
            <div key={label} className='min-w-0'>
              <dt className='logv2-d__k'>{label}</dt>
              <dd className='logv2-d__v'>{value}</dd>
            </div>
          ) : null,
        )}
      </dl>
    </section>
  );
}

async function verifiedBody(
  requestId: string,
  part: number,
  index: number,
  body: Body,
) {
  const { data } = await API.post<Blob>(
    `/api/log/capture/${encodeURIComponent(requestId)}/export/${index}?part=${part}`,
    null,
    { skipErrorHandler: true, responseType: 'blob' },
  );
  if (data.size !== body.bytes) throw new Error('invalid size');
  const hash = await crypto.subtle.digest('SHA-256', await data.arrayBuffer());
  if (
    Array.from(new Uint8Array(hash), (v) =>
      v.toString(16).padStart(2, '0'),
    ).join('') !== body.sha256
  )
    throw new Error('invalid digest');
  return data;
}
async function exportBody(
  requestId: string,
  part: number,
  index: number,
  body: Body,
) {
  const data = await verifiedBody(requestId, part, index, body);
  const link = document.createElement('a');
  link.download = `capture-${part}-${index}.bin`;
  link.href = URL.createObjectURL(data);
  link.click();
  window.setTimeout(() => URL.revokeObjectURL(link.href), 30000);
}

// Parse only the manually requested, digest-verified export. Never fetch URLs.
function inputImages(value: unknown) {
  const found: Blob[] = [];
  const visit = (v: unknown, depth: number, mime?: string) => {
    if (depth > 64 || found.length >= 12) return;
    if (typeof v === 'string') {
      const match = /^data:(image\/(?:png|jpeg|webp|gif));base64,/i.exec(v);
      const type = match?.[1] ?? mime;
      if (!type || !/^image\/(png|jpeg|webp|gif)$/i.test(type)) return;
      try {
        const raw = atob(v.slice(match?.[0].length ?? 0));
        if (raw.length > 0)
          found.push(
            new Blob([Uint8Array.from(raw, (c) => c.charCodeAt(0))], { type }),
          );
      } catch {
        return;
      }
    } else if (v && typeof v === 'object') {
      const obj = v as Record<string, unknown>;
      const kind = obj.mime_type ?? obj.mimeType ?? obj.media_type;
      for (const [key, item] of Object.entries(obj))
        visit(
          item,
          depth + 1,
          key === 'data' && typeof kind === 'string' ? kind : undefined,
        );
    }
  };
  visit(value, 0);
  return found;
}
function ImagePreview({
  images,
  labels,
}: {
  images: Blob[];
  labels: Record<string, string>;
}) {
  const [urls, setUrls] = useState<string[]>([]);
  useEffect(() => {
    const links = images.map((image) => URL.createObjectURL(image));
    setUrls(links);
    return () => links.forEach((url) => URL.revokeObjectURL(url));
  }, [images]);
  return (
    <div className='flex w-full flex-wrap gap-2'>
      {images.length === 0
        ? labels.noImages
        : urls.map((url, i) => (
            <img
              key={url}
              src={url}
              className='max-h-48 max-w-full object-contain'
              alt={labels.previewImages + ' ' + (i + 1)}
            />
          ))}
    </div>
  );
}
function Archive({
  id,
  labels,
}: {
  id: string;
  labels: Record<string, string>;
}) {
  const [manifest, setManifest] = useState<Manifest>();
  const [parts, setParts] = useState<number[]>([]);
  const [busy, setBusy] = useState(false);
  const [failed, setFailed] = useState(false);
  const base = `/api/log/capture/${encodeURIComponent(id)}`;
  const part = manifest?.part ?? 0;
  const [preview, setPreview] = useState<{ index: number; images: Blob[] }>();
  // Each explicit preview uses the same audited POST as download.
  const run = async (action: () => Promise<void>) => {
    if (busy) return;
    setBusy(true);
    setFailed(false);
    try {
      await action();
    } catch {
      setFailed(true);
    } finally {
      setBusy(false);
    }
  };
  const inspect = (selected: number) =>
    void run(async () => {
      setPreview(undefined);
      const { data } = await API.get<Manifest>(
        base + (selected ? `?part=${selected}` : '?parts=1'),
        { skipErrorHandler: true, disableDuplicate: true },
      );
      if (selected === 0) setParts((data.parts ?? []).filter((n) => n > 0));
      setManifest(data);
    });
  return (
    <div className='flex min-w-0 flex-col items-start gap-2'>
      <div className='logv2-d__foot'>
        <Button
          size='xs'
          variant='secondary'
          disabled={busy}
          onClick={() => inspect(0)}
        >
          {labels.archive}
        </Button>
        <span className='logv2-d__k'>{labels.archiveInfo}</span>
      </div>
      {failed ? (
        <span role='alert' className='logv2-d__v'>
          {labels.unavailable}
        </span>
      ) : null}
      {manifest ? (
        <div className='flex w-full min-w-0 flex-col gap-2'>
          <div className='logv2-d__foot' aria-live='polite'>
            <span>{labels[manifest.state] ?? labels.unavailable}</span>
            {manifest.reason ? (
              <span className='logv2-d__k'>{manifest.reason}</span>
            ) : null}
            {parts.length > 0 ? (
              <label>
                {labels.part}{' '}
                <select
                  className='bg-transparent text-base'
                  disabled={busy}
                  value={part}
                  onChange={(event) => inspect(Number(event.target.value))}
                >
                  {[0, ...parts].map((n) => (
                    <option key={n} value={n}>
                      {n}
                    </option>
                  ))}
                </select>
              </label>
            ) : null}
          </div>
          {manifest.bodies?.map((body, index) => (
            <div
              key={index}
              className='flex min-w-0 flex-wrap items-center justify-between gap-2'
            >
              <div className='min-w-0 flex-1'>
                <p className='logv2-d__v'>
                  {[
                    labels[body.side],
                    body.representation === 'media_metadata'
                      ? labels.mediaMetadata
                      : null,
                    body.mime,
                    body.file_id,
                    body.width && body.height
                      ? String(body.width) + ' × ' + body.height
                      : null,
                    body.expires_at
                      ? labels.expiresAt +
                        ' ' +
                        new Date(body.expires_at * 1000).toLocaleString()
                      : null,
                    body.input_files
                      ? labels.inputFiles + ' ' + body.input_files
                      : null,
                    body.representation === 'folded_json'
                      ? `SSE ${body.observed_bytes.toLocaleString()} B → ${labels.folded_json}`
                      : null,
                    body.send ? `#${body.send}` : null,
                    body.status,
                    `${(body.representation === 'media_metadata' ? body.observed_bytes : body.bytes).toLocaleString()} B`,
                    !body.complete && body.side !== 'fault_fragment'
                      ? labels.incomplete
                      : null,
                    body.reason,
                  ]
                    .filter(Boolean)
                    .join(' · ')}
                </p>
                <p
                  title={body.observed_sha256 || body.sha256}
                  className='logv2-d__k logv2-mono truncate'
                >
                  SHA-256 {body.observed_sha256 || body.sha256}
                </p>
              </div>
              {body.input_files && body.bytes <= 16 * 1024 * 1024 ? (
                <Button
                  size='xs'
                  variant='link'
                  disabled={busy}
                  onClick={() => {
                    if (preview?.index === index) {
                      setPreview(undefined);
                      return;
                    }
                    void run(async () => {
                      setPreview(undefined);
                      const data = await verifiedBody(id, part, index, body);
                      setPreview({
                        index,
                        images: inputImages(JSON.parse(await data.text())),
                      });
                    });
                  }}
                >
                  {preview?.index === index
                    ? labels.hideImages
                    : labels.previewImages}
                </Button>
              ) : null}
              {body.representation !== 'media_metadata' ? (
                <Button
                  variant='link'
                  size='xs'
                  disabled={busy}
                  onClick={() =>
                    void run(() => exportBody(id, part, index, body))
                  }
                >
                  {body.representation ? labels.exportCapture : labels.download}
                </Button>
              ) : null}
              {preview?.index === index ? (
                <ImagePreview images={preview.images} labels={labels} />
              ) : null}
            </div>
          ))}
        </div>
      ) : null}
    </div>
  );
}

export function DispatchDetails({
  dispatches,
  requestId,
}: {
  dispatches: unknown;
  requestId: string;
}) {
  const { t } = useTranslation(['channels', 'translation'], {
    nsMode: 'fallback',
    useSuspense: false,
  });
  const sends = Array.isArray(dispatches)
    ? dispatches.filter(
        (s): s is Dispatch => s != null && Number.isInteger(s.sequence),
      )
    : [];
  const mayInspect = requestId && isRoot();
  if (!sends.length && !mayInspect) return null;
  const labels = words(t);
  return (
    <details className='min-w-0'>
      <summary className='logv2-d__v cursor-pointer font-medium'>
        {labels.dispatches}
        {sends.length ? ` · ${sends.length}` : ''}
      </summary>
      <div className='mt-3 flex min-w-0 flex-col gap-4'>
        {sends.map((s) => (
          <Send key={s.sequence} labels={labels} send={s} t={t} />
        ))}
        {mayInspect ? (
          <Archive key={requestId} id={requestId} labels={labels} />
        ) : null}
      </div>
    </details>
  );
}
