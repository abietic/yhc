import {createHighlighterCore} from 'shiki/core';
import {createJavaScriptRegexEngine} from 'shiki/engine/javascript';
import github from 'shiki/themes/github-light.mjs';
import js from 'shiki/langs/javascript.mjs';
import ts from 'shiki/langs/typescript.mjs';
import go from 'shiki/langs/go.mjs';
import json from 'shiki/langs/json.mjs';
import python from 'shiki/langs/python.mjs';
import shell from 'shiki/langs/shellscript.mjs';
import mermaid from 'shiki/langs/mermaid.mjs';

const highlighter = createHighlighterCore({
  themes: [github], langs: [js, ts, go, json, python, shell, mermaid], engine: createJavaScriptRegexEngine(),
});
const languages: Record<string, string> = {js:'javascript', javascript:'javascript', ts:'typescript', typescript:'typescript', go:'go', json:'json', py:'python', python:'python', sh:'shellscript', bash:'shellscript', shell:'shellscript', mermaid:'mermaid'};

export async function highlight(source: string, language: string) {
  if (!Object.hasOwn(languages, language) || source.length > 32768) return null;
  return (await highlighter).codeToTokens(source, {lang: languages[language], theme: 'github-light'}).tokens;
}
