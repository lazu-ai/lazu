/* The first-generation snippets on the empty 生成任务 view: curl and Python,
 * for a video and for an image. `KEY_SLOT` marks where the Key goes; the
 * view puts the masked Key there on screen and the full one in the copy. */

export type SnippetKind = 'image' | 'video';
export type SnippetLang = 'curl' | 'python';

export const KEY_SLOT = '__LAZU_KEY__';

export const SNIPPET_MODELS = {
  image: 'seedream-5.0-pro',
  video: 'seedance-2.5',
} as const;

type SnippetCopy = {
  imagePrompt: string;
  videoPrompt: string;
  waitComment: string;
};

export function taskSnippet(
  kind: SnippetKind,
  lang: SnippetLang,
  base: string,
  copy: SnippetCopy,
): string {
  const auth = `"Authorization: Bearer ${KEY_SLOT}"`;
  if (lang === 'curl' && kind === 'image')
    return `curl ${base}/v1/images/generations \\
  -H ${auth} \\
  -H "Content-Type: application/json" \\
  -d '{
    "model": "${SNIPPET_MODELS.image}",
    "prompt": "${copy.imagePrompt}"
  }'`;
  if (lang === 'curl')
    return `curl ${base}/v1/videos \\
  -H ${auth} \\
  -H "Content-Type: application/json" \\
  -d '{
    "model": "${SNIPPET_MODELS.video}",
    "prompt": "${copy.videoPrompt}"
  }'

# ${copy.waitComment}
curl "${base}/v1/videos/<task_id>?wait=60" \\
  -H ${auth}`;
  if (kind === 'image')
    return `import requests

r = requests.post(
    "${base}/v1/images/generations",
    headers={"Authorization": "Bearer ${KEY_SLOT}"},
    json={"model": "${SNIPPET_MODELS.image}",
          "prompt": "${copy.imagePrompt}"},
)
print(r.json()["data"][0])`;
  return `import requests

api = "${base}/v1/videos"
h = {"Authorization": "Bearer ${KEY_SLOT}"}
job = requests.post(api, headers=h, json={"model": "${SNIPPET_MODELS.video}",
    "prompt": "${copy.videoPrompt}"}).json()
while job["status"] not in ("succeeded", "failed"):
    job = requests.get(f"{api}/{job['id']}", headers=h,
                       params={"wait": 60}).json()
print(job.get("artifact"))`;
}
