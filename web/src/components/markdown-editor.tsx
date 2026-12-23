import CodeMirror, { EditorView } from '@uiw/react-codemirror';
import { markdown } from '@codemirror/lang-markdown';
import { useWorkspace } from '@/lib/workspace';
import { cn } from '@/utils/cn';
import './markdown-editor.css';

export function MarkdownEditor({
  value,
  onChange,
  placeholder,
  className,
  autoFocus,
}: {
  value: string;
  onChange: (value: string) => void;
  placeholder?: string;
  className?: string;
  autoFocus?: boolean;
}) {
  const { dark } = useWorkspace();
  return (
    <div className={cn('overflow-hidden rounded-md border bg-background', className)}>
      <CodeMirror
        value={value}
        onChange={onChange}
        placeholder={placeholder}
        autoFocus={autoFocus}
        theme={dark ? 'dark' : 'light'}
        extensions={[markdown(), EditorView.lineWrapping]}
        className={cn('folio-markdown-editor text-[13px]', className)}
        style={{ backgroundColor: 'transparent' }}
        basicSetup={{
          lineNumbers: false,
          foldGutter: false,
          highlightActiveLine: false,
          highlightActiveLineGutter: false,
          autocompletion: false,
          searchKeymap: false,
        }}
      />
    </div>
  );
}
