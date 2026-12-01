import { useEffect, useState } from 'react';
import { schemaApi } from '../api/config';
import JsonYamlEditor from './JsonYamlEditor';

interface StepSequenceEditorProps {
  value: string;
  onChange: (value: string) => void;
  orgId: string;
}

export default function StepSequenceEditor({ value, onChange, orgId }: StepSequenceEditorProps) {
  const [schema, setSchema] = useState<any>(null);
  const [loading, setLoading] = useState<boolean>(true);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    // Fetch the step sequence schema from the API
    const fetchSchema = async () => {
      try {
        setLoading(true);
        const schemaData = await schemaApi.getStepSequenceSchema({ orgId });
        setSchema(schemaData);
        setError(null);
      } catch (err: any) {
        console.error('Error fetching step sequence schema:', err);
        setError(err.message);
      } finally {
        setLoading(false);
      }
    };

    fetchSchema();
  }, [orgId]);

  if (loading) {
    return (
      <div className="flex items-center justify-center h-96 bg-panel-2 rounded-md">
        <div className="text-muted">Loading editor...</div>
      </div>
    );
  }

  if (error) {
    return (
      <div className="p-4 bg-err-bg border border-err-border rounded-md">
        <p className="text-err-text font-medium">Failed to load editor</p>
        <p className="text-err-text text-ui mt-1">{error}</p>
      </div>
    );
  }

  return <JsonYamlEditor value={value} onChange={onChange} schema={schema} />;
}
