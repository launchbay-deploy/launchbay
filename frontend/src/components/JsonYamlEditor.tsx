import { useEffect, useState, useRef } from 'react';
import { useTheme } from '../theme/ThemeProvider';
import { useScrollLock } from '../hooks/useScrollLock';
import Editor, { loader } from '@monaco-editor/react';
import type { editor } from 'monaco-editor';
import * as yaml from 'js-yaml';
import { configureMonacoYaml } from 'monaco-yaml';
import * as monaco from 'monaco-editor';
// @ts-ignore
import editorWorker from 'monaco-editor/esm/vs/editor/editor.worker?worker';
// @ts-ignore
import jsonWorker from 'monaco-editor/esm/vs/language/json/json.worker?worker';
// @ts-ignore
import yamlWorker from '../yaml.worker.js?worker';

// Configure Monaco to use local instance instead of CDN
loader.config({ monaco });

type Format = 'json' | 'yaml';

interface JsonYamlEditorProps {
  value: string;
  onChange: (value: string) => void;
  schema?: any;
  height?: string;
  /** The format shown first. Either way, value and onChange are JSON. */
  defaultFormat?: Format;
}

function convertJsonToYaml(jsonString: string): string {
  try {
    const obj = JSON.parse(jsonString);
    return yaml.dump(obj, { indent: 2, lineWidth: -1 });
  } catch (err) {
    // If conversion fails, return the original string
    console.error('Failed to convert JSON to YAML:', err);
    return jsonString;
  }
}

function convertYamlToJson(yamlString: string): string {
  try {
    const obj = yaml.load(yamlString);
    return JSON.stringify(obj, null, 2);
  } catch (err) {
    // If conversion fails, return the original string
    console.error('Failed to convert YAML to JSON:', err);
    return yamlString;
  }
}

export default function JsonYamlEditor({ value, onChange, schema, height = '100%', defaultFormat = 'json' }: JsonYamlEditorProps) {
  const { resolved } = useTheme();
  const [format, setFormat] = useState<Format>(defaultFormat);
  const [displayValue, setDisplayValue] = useState<string>(() =>
    defaultFormat === 'yaml' ? convertJsonToYaml(value) : value,
  );
  const [isMaximized, setIsMaximized] = useState<boolean>(false);
  useScrollLock(isMaximized);
  const editorRef = useRef<editor.IStandaloneCodeEditor | null>(null);
  // The last value this editor passed to onChange. A value prop equal to it is
  // the parent echoing an edit back, not a new document to show.
  const lastEmittedRef = useRef<string | undefined>(undefined);
  const monacoYamlRef = useRef<any>(null);
  const monacoRef = useRef<typeof monaco | null>(null);

  // Show a value that changes from outside, such as what a save returned, in
  // the format on screen. Our own edits coming back are left alone, so the
  // text keeps its comments and layout while it is typed.
  useEffect(() => {
    if (value === lastEmittedRef.current) return;
    lastEmittedRef.current = undefined;
    setDisplayValue(format === 'yaml' ? convertJsonToYaml(value) : value);
  }, [value]);

  // Update YAML schema when schema prop changes
  useEffect(() => {
    if (schema && monacoYamlRef.current) {
      monacoYamlRef.current.update({
        enableSchemaRequest: true,
        hover: true,
        completion: true,
        validate: true,
        format: true,
        schemas: [
          {
            uri: 'http://myserver/schema.json',
            fileMatch: ['*.yaml', '*.yml', 'inmemory://**/*.yaml'],
            schema: schema,
          },
        ],
      });
    }
  }, [schema]);

  // Cleanup monaco-yaml on unmount
  useEffect(() => {
    return () => {
      if (monacoYamlRef.current) {
        monacoYamlRef.current.dispose();
      }
    };
  }, []);

  const handleFormatToggle = (newFormat: Format) => {
    if (newFormat === format) return;

    try {
      let convertedValue: string;

      if (newFormat === 'yaml') {
        // Converting from JSON to YAML
        convertedValue = convertJsonToYaml(displayValue);
      } else {
        // Converting from YAML to JSON
        convertedValue = convertYamlToJson(displayValue);
      }

      setFormat(newFormat);
      setDisplayValue(convertedValue);
    } catch (err) {
      console.error('Format conversion failed:', err);
    }
  };

  const handleBeforeMount = (monacoInstance: any) => {
    // Configure workers BEFORE Monaco tries to use them
    window.MonacoEnvironment = {
      getWorker(_: any, label: string) {
        if (label === 'json') {
          return new jsonWorker();
        }
        if (label === 'yaml') {
          return new yamlWorker();
        }
        return new editorWorker();
      },
    };

    try {
      // Configure Monaco YAML support
      monacoYamlRef.current = configureMonacoYaml(monacoInstance, {
        enableSchemaRequest: true,
        hover: true,
        completion: true,
        validate: true,
        format: true,
        schemas: schema ? [
          {
            uri: 'http://myserver/schema.json',
            fileMatch: ['*.yaml', '*.yml', 'inmemory://**/*.yaml'],
            schema: schema,
          },
        ] : [],
      });

      console.log('Monaco YAML configured successfully');
    } catch (err) {
      console.error('Failed to configure monaco-yaml:', err);
    }

    if (schema) {
      // Configure Monaco to use the fetched schema for JSON validation and autocomplete
      monacoInstance.languages.json.jsonDefaults.setDiagnosticsOptions({
        validate: true,
        schemas: [
          {
            uri: 'http://myserver/schema.json',
            fileMatch: ['*'], // Apply to all JSON files in this editor
            schema: schema,
          },
        ],
      });
    }
  };

  const handleEditorDidMount = (editor: editor.IStandaloneCodeEditor, monacoInstance: any) => {
    editorRef.current = editor;
  };

  const handleEditorChange = (value: string | undefined) => {
    if (value !== undefined) {
      setDisplayValue(value);

      // Always pass JSON to parent component
      const jsonValue = format === 'yaml' ? convertYamlToJson(value) : value;
      lastEmittedRef.current = jsonValue;
      onChange(jsonValue);
    }
  };

  const containerClasses = isMaximized
    ? 'fixed inset-4 z-50 border border-line rounded-md overflow-hidden bg-panel shadow-menu flex flex-col'
    : 'border border-line rounded-md overflow-hidden h-full flex flex-col';

  return (
    <>
      {/* Backdrop when maximized */}
      {isMaximized && (
        <div
          className="fixed inset-0 bg-black bg-opacity-50 z-40"
          onClick={() => setIsMaximized(false)}
        />
      )}

      <div className={containerClasses}>
        {/* Format Toggle */}
        <div className="flex items-center gap-2 px-3 py-2 bg-head border-b border-line">
          <div className="flex items-center gap-2 flex-1">
            <span className="text-ui text-faint mr-2">Format:</span>
            <button
              onClick={() => handleFormatToggle('json')}
              className={`px-3 py-1 text-ui-sm font-medium rounded transition-colors ${
                format === 'json'
                  ? 'bg-info-bg text-info-text border border-info-border'
                  : 'bg-panel-2 text-dim hover:bg-hover'
              }`}
            >
              JSON
            </button>
            <button
              onClick={() => handleFormatToggle('yaml')}
              className={`px-3 py-1 text-ui-sm font-medium rounded transition-colors ${
                format === 'yaml'
                  ? 'bg-info-bg text-info-text border border-info-border'
                  : 'bg-panel-2 text-dim hover:bg-hover'
              }`}
            >
              YAML
            </button>
          </div>

          {/* Maximize/Minimize button */}
          <button
            onClick={() => setIsMaximized(!isMaximized)}
            className="p-1.5 bg-panel-2 border border-line hover:bg-hover text-dim rounded flex items-center justify-center flex-shrink-0"
            title={isMaximized ? 'Minimize' : 'Maximize'}
            aria-label={isMaximized ? 'Minimize' : 'Maximize'}
          >
            {isMaximized ? (
              <svg className="w-4 h-4" fill="none" stroke="currentColor" viewBox="0 0 24 24">
                <path strokeLinecap="round" strokeLinejoin="round" strokeWidth={2} d="M6 18L18 6M6 6l12 12" />
              </svg>
            ) : (
              <svg className="w-4 h-4" fill="none" stroke="currentColor" viewBox="0 0 24 24">
                <path strokeLinecap="round" strokeLinejoin="round" strokeWidth={2} d="M4 8V4m0 0h4M4 4l5 5m11-1V4m0 0h-4m4 0l-5 5M4 16v4m0 0h4m-4 0l5-5m11 5l-5-5m5 5v-4m0 4h-4" />
              </svg>
            )}
          </button>
        </div>

        {/* Editor */}
        <div className="flex-1">
          <Editor
            height={isMaximized ? '100%' : height}
            language={format}
            path={format === 'yaml' ? 'inmemory://model.yaml' : 'inmemory://model.json'}
            value={displayValue}
            beforeMount={handleBeforeMount}
            onChange={handleEditorChange}
            onMount={handleEditorDidMount}
            // Monaco ships its own themes rather than reading CSS, so the
            // one in use has to be chosen explicitly from the resolved theme.
            theme={resolved === 'dark' ? 'vs-dark' : 'vs'}
            options={{
              minimap: { enabled: false },
              fontSize: 14,
              lineNumbers: 'on',
              scrollBeyondLastLine: false,
              automaticLayout: true,
              formatOnPaste: true,
              formatOnType: true,
              tabSize: 2,
            }}
          />
        </div>
      </div>
    </>
  );
}
