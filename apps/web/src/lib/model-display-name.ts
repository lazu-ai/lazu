/** Public Seed names; API snippets and copy controls retain the canonical ID. */
export function modelDisplayName(id: string, name?: string): string {
  switch (id) {
    case 'seedream-5.0-flash':
      return 'Seedream 5.0 Flash';
    case 'seedream-5.0-lite':
      return 'Seedream 5.0 Lite';
    case 'seedream-5.0-pro':
      return 'Seedream 5.0 Pro';
    case 'seedream-4.5':
      return 'Seedream 4.5';
    case 'seed-2.0-pro':
      return 'Seed 2.0 Pro';
    case 'seed-2.1-turbo':
      return 'Seed 2.1 Turbo';
    default:
      return name || id;
  }
}

const titleWord = (word: string) =>
  word ? word[0].toUpperCase() + word.slice(1) : word;
const isDigits = (word: string) => /^\d+$/.test(word);

/** How the maker writes an id, for tables that have no catalog name:
 *  claude-opus-5-5 → "Claude Opus 5.5", gpt-6.2-sol → "GPT-6.2 Sol".
 *  Mirrors internal/publicsite DisplayName; unknown shapes keep the id. */
export function prettyModelName(id: string, name?: string): string {
  const named = modelDisplayName(id, name);
  if (named !== id) return named;
  const lower = id.toLowerCase();
  const parts = id.split('-');
  if (lower.startsWith('claude-')) {
    const words = ['Claude'];
    const version: string[] = [];
    for (const part of parts.slice(1)) {
      if (isDigits(part) && part.length < 3) version.push(part);
      else if (!isDigits(part)) words.push(titleWord(part));
    }
    if (version.length) words.push(version.join('.'));
    return words.join(' ');
  }
  if (lower.startsWith('gpt-') && parts.length >= 2) {
    let out = `GPT-${parts[1]}`;
    for (let index = 2; index < parts.length; index += 1) {
      if (isDigits(parts[index]) && parts[index].length === 4)
        return `${out} (${parts.slice(index).join('-')})`;
      out += ` ${titleWord(parts[index])}`;
    }
    return out;
  }
  if (/^(gemini-|deepseek-|kimi-|qwen|seed-|seedream-|seedance-)/.test(lower)) {
    return parts
      .map((part, index) => {
        if (index === 0 && part.toLowerCase() === 'deepseek') return 'DeepSeek';
        if (/^k\d+$/.test(part)) return part.toUpperCase();
        return titleWord(part);
      })
      .join(' ');
  }
  if (lower.startsWith('glm-')) return `GLM-${parts.slice(1).join(' ')}`;
  return id;
}
