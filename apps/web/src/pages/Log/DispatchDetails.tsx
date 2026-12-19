import { useEffect, useState } from 'react';
import { useTranslation } from 'react-i18next';
import { Button } from '../../components/ui/button';
import { API } from '../../helpers/api';
import { isRoot } from '../../helpers/utils';
import { useModelOpsSourcesQuery } from '../../hooks/models/useModelOpsQuery';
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
  channel: t('page.console.log.d.sendChannel'),
  status: t('page.console.log.d.sendStatus'),
  firstByte: t('page.console.log.d.firstByte'),
  time: t('page.console.log.d.sendTime'),
  note: t('page.console.log.d.sendNote'),
  ok: t('page.console.log.d.sendOk'),
  estimatedUsage: t('page.console.log.d.sendEstimated'),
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
  interrupted: t('page.console.log.d.interrupted'),
  canceled: t('page.console.log.d.canceled'),
});

/** "0.62s", "7.9s", "94s": the reading precision of a timeline. */
const seconds = (value?: number) =>
  value == null || value < 0
    ? undefined
    : value < 1
      ? `${value.toFixed(2)}s`
      : value < 100
        ? `${value.toFixed(1)}s`
        : `${Math.round(value)}s`;

const failed = (s: Dispatch) =>
  Boolean(s.canceled || s.error_code || (s.http_status ?? 0) >= 400);
const estimated = (s: Dispatch) =>
  s.usage_source?.input === 'local_estimate' ||
  s.usage_source?.output === 'local_estimate';

/** A send is worth an operator's look when the request was retried, a send
 *  failed, or the bill rests on the gateway's own estimate. A clean single
 *  send says nothing the rest of the detail does not. */
const sendsNeedLook = (sends: Dispatch[]) =>
  sends.length > 1 || sends.some((s) => failed(s) || estimated(s));

function SendTable({
  channelNames,
  labels,
  model,
  sends,
  t,
}: {
  channelNames: Record<string, string>;
  labels: Record<string, string>;
  model: string;
  sends: Dispatch[];
  t: TFunction;
}) {
  // A failed send records only its channel's number; the channels that
  // carry this model give the rest of the names. That list is root-only.
  const sources = useModelOpsSourcesQuery(
    model,
    48,
    Boolean(model) && isRoot(),
  );
  // The log's own short failure words (模型繁忙), else the code itself.
  const failText = (code: string) =>
    String(t(`page.console.log.fail.${code}`, { defaultValue: code }));
  const names: Record<string, string> = { ...channelNames };
  for (const source of sources.data?.items ?? []) {
    names[String(source.internal_id)] ??= source.name;
  }
  const note = (s: Dispatch) => {
    if (s.canceled) return labels.canceled;
    if (failed(s))
      return [...new Set([s.retry_reason, s.error_code].filter(Boolean))]
        .map((code) => failText(String(code)))
        .join(' · ');
    if (estimated(s)) return labels.estimatedUsage;
    if (s.delivery === 'interrupted') return labels.interrupted;
    return labels.ok;
  };
  return (
    <div className='logv2-sends'>
      <table>
        <thead>
          <tr>
            <th>#</th>
            <th>{labels.channel}</th>
            <th>{labels.status}</th>
            <th className='logv2-sends__num'>{labels.firstByte}</th>
            <th className='logv2-sends__num'>TTFT</th>
            <th className='logv2-sends__num'>{labels.time}</th>
            <th>{labels.note}</th>
          </tr>
        </thead>
        <tbody>
          {sends.map((s) => {
            const bad = failed(s);
            const code = s.http_status || s.client_status;
            const name = names[String(s.channel_id)];
            return (
              <tr key={s.sequence}>
                <td className='logv2-mono'>#{s.sequence}</td>
                <td>
                  <span className='logv2-mono'>{s.channel_id}</span>
                  {name ? ` · ${name}` : ''}
                </td>
                <td>
                  <span
                    className='logv2-sends__code'
                    data-tone={bad ? 'bad' : undefined}
                  >
                    {code || (s.canceled ? labels.canceled : '—')}
                  </span>
                </td>
                <td className='logv2-sends__num'>
                  {seconds(
                    s.first_byte_us == null
                      ? undefined
                      : s.first_byte_us / 1_000_000,
                  ) ?? '—'}
                </td>
                <td className='logv2-sends__num'>
                  {seconds(
                    s.first_output_ms == null
                      ? undefined
                      : s.first_output_ms / 1000,
                  ) ?? '—'}
                </td>
                <td className='logv2-sends__num'>
                  {seconds(
                    s.complete_ms == null ? undefined : s.complete_ms / 1000,
                  ) ?? '—'}
                </td>
                <td
                  className={
                    bad || estimated(s) ? 'logv2-sends__note--bad' : undefined
                  }
                >
                  {note(s)}
                </td>
              </tr>
            );
          })}
        </tbody>
      </table>
    </div>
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
  channelNames,
  dispatches,
  model,
  requestId,
}: {
  /** Channel names the row knows, by id; others show the id alone. */
  channelNames: Record<string, string>;
  dispatches: unknown;
  model: string;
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
  const look = sendsNeedLook(sends);
  // The archive is root's only way to the bodies, so it stays reachable on
  // a clean request even though the table does not show.
  const mayInspect = Boolean(requestId) && isRoot();
  if (!look && !mayInspect) return null;
  const labels = words(t);
  return (
    <section className='logv2-d__sends'>
      {look ? (
        <>
          <h4 className='logv2-d__h'>
            {labels.dispatches}{' '}
            <span className='logv2-sends__count'>
              {t('page.console.log.d.sendCount', { count: sends.length })}
            </span>
          </h4>
          <SendTable
            channelNames={channelNames}
            labels={labels}
            model={model}
            sends={sends}
            t={t}
          />
        </>
      ) : null}
      {mayInspect ? (
        <Archive key={requestId} id={requestId} labels={labels} />
      ) : null}
    </section>
  );
}
