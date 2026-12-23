import { useEffect, useRef } from 'react';
import Editor, { loader, type BeforeMount, type OnMount } from '@monaco-editor/react';
import * as monaco from 'monaco-editor';
import editorWorker from 'monaco-editor/editor/editor.worker?worker';
import jsonWorker from 'monaco-editor/language/json/json.worker?worker';
import cssWorker from 'monaco-editor/language/css/css.worker?worker';
import htmlWorker from 'monaco-editor/language/html/html.worker?worker';
import tsWorker from 'monaco-editor/language/typescript/ts.worker?worker';
import { useWorkspace } from '@/lib/workspace';
import { cn } from '@/utils/cn';

type MonacoEnvironment = {
  getWorker: (_moduleId: string, label: string) => Worker;
};

(globalThis as unknown as { MonacoEnvironment: MonacoEnvironment }).MonacoEnvironment = {
  getWorker(_moduleId, label) {
    switch (label) {
      case 'json':
        return new jsonWorker();
      case 'css':
      case 'scss':
      case 'less':
        return new cssWorker();
      case 'html':
      case 'handlebars':
      case 'razor':
        return new htmlWorker();
      case 'typescript':
      case 'javascript':
        return new tsWorker();
      default:
        return new editorWorker();
    }
  },
};

loader.config({ monaco });

const languageByExtension: Record<string, string> = {
  bash: 'shell',
  bat: 'bat',
  c: 'cpp',
  cc: 'cpp',
  cfg: 'ini',
  clj: 'clojure',
  cljs: 'clojure',
  cmd: 'bat',
  conf: 'ini',
  cpp: 'cpp',
  cs: 'csharp',
  css: 'css',
  csv: 'plaintext',
  cxx: 'cpp',
  dart: 'dart',
  ex: 'elixir',
  exs: 'elixir',
  go: 'go',
  gql: 'graphql',
  graphql: 'graphql',
  h: 'cpp',
  hpp: 'cpp',
  htm: 'html',
  html: 'html',
  ini: 'ini',
  java: 'java',
  js: 'javascript',
  json: 'json',
  jsonc: 'json',
  jsx: 'javascript',
  kt: 'kotlin',
  kts: 'kotlin',
  less: 'less',
  log: 'plaintext',
  lua: 'lua',
  md: 'markdown',
  mdx: 'markdown',
  markdown: 'markdown',
  php: 'php',
  proto: 'protobuf',
  ps1: 'powershell',
  py: 'python',
  r: 'r',
  rb: 'ruby',
  rs: 'rust',
  scss: 'scss',
  sh: 'shell',
  sql: 'sql',
  svg: 'xml',
  swift: 'swift',
  toml: 'ini',
  ts: 'typescript',
  tsv: 'plaintext',
  tsx: 'typescript',
  txt: 'plaintext',
  xml: 'xml',
  yaml: 'yaml',
  yml: 'yaml',
  zsh: 'shell',
};

export function languageForFilename(filename: string): string {
  const base = filename.trim().toLowerCase();
  if (base === 'dockerfile' || base.startsWith('dockerfile.')) return 'dockerfile';
  if (base === '.env' || base.startsWith('.env.')) return 'ini';
  const dot = base.lastIndexOf('.');
  if (dot < 0) return 'plaintext';
  return languageByExtension[base.slice(dot + 1)] ?? 'plaintext';
}

export function MonacoTextEditor({
  value,
  onChange,
  filename,
  onSave,
  readOnly = false,
  className,
}: {
  value: string;
  onChange: (value: string) => void;
  filename: string;
  onSave?: () => void;
  readOnly?: boolean;
  className?: string;
}) {
  const { dark } = useWorkspace();
  const saveRef = useRef(onSave);
  useEffect(() => {
    saveRef.current = onSave;
  }, [onSave]);

  const handleBeforeMount: BeforeMount = (instance) => {
    instance.languages.typescript?.typescriptDefaults.setDiagnosticsOptions({
      noSemanticValidation: true,
      noSyntaxValidation: false,
    });
    instance.languages.typescript?.javascriptDefaults.setDiagnosticsOptions({
      noSemanticValidation: true,
      noSyntaxValidation: false,
    });
  };

  const handleMount: OnMount = (editor, instance) => {
    editor.addCommand(instance.KeyMod.CtrlCmd | instance.KeyCode.KeyS, () => {
      saveRef.current?.();
    });
  };

  return (
    <div className={cn('overflow-hidden rounded-md border bg-background', className)}>
      <Editor
        value={value}
        onChange={(next) => onChange(next ?? '')}
        language={languageForFilename(filename)}
        theme={dark ? 'vs-dark' : 'light'}
        beforeMount={handleBeforeMount}
        onMount={handleMount}
        loading={<div className="grid h-full place-items-center text-sm text-muted-foreground">Loading editor...</div>}
        height="100%"
        options={{
          ariaLabel: `Text editor for ${filename}`,
          readOnly,
          automaticLayout: true,
          minimap: { enabled: false },
          fontSize: 13,
          lineHeight: 21,
          fontFamily: "'Geist Mono', ui-monospace, SFMono-Regular, Menlo, Consolas, monospace",
          fontLigatures: true,
          scrollBeyondLastLine: false,
          wordWrap: 'on',
          tabSize: 2,
          insertSpaces: true,
          padding: { top: 12, bottom: 12 },
          smoothScrolling: true,
          cursorBlinking: 'smooth',
          renderLineHighlight: 'line',
          renderWhitespace: 'selection',
          scrollbar: {
            verticalScrollbarSize: 10,
            horizontalScrollbarSize: 10,
            useShadows: false,
          },
          overviewRulerBorder: false,
          bracketPairColorization: { enabled: true },
        }}
      />
    </div>
  );
}
