import { describe, expect, it } from 'vitest';
import type { TargetVariableResponseModel } from '../generated/src/models';
import {
  editorText,
  readEditedDocument,
  refusalProblems,
  strandedEntries,
  targetVariablesSchema,
} from './targetVariables';

const variable = (name: string, entries: TargetVariableResponseModel['entries']): TargetVariableResponseModel => ({
  name,
  entries,
});

describe('editorText', () => {
  it('is the saved document as the API takes it back', () => {
    const text = editorText({
      variables: [variable('target_server', [{ dimensions: {}, value: 'non-prod', priority: 50 }])],
    });
    expect(JSON.parse(text)).toEqual({
      variables: [{ name: 'target_server', entries: [{ dimensions: {}, value: 'non-prod', priority: 50 }] }],
    });
  });

  it('reads as an empty list when there are none', () => {
    expect(JSON.parse(editorText({ variables: null }))).toEqual({ variables: [] });
    expect(JSON.parse(editorText(undefined))).toEqual({ variables: [] });
  });
});

describe('readEditedDocument', () => {
  it('reads a document with a list of variables', () => {
    const result = readEditedDocument('{"variables":[{"name":"a","entries":[{"value":"x"}]}]}');
    expect(result).toEqual({ document: { variables: [{ name: 'a', entries: [{ value: 'x' }] }] } });
  });

  it('accepts an empty list, which is how every variable is removed', () => {
    expect(readEditedDocument('{"variables":[]}')).toEqual({ document: { variables: [] } });
  });

  it('refuses text that does not parse', () => {
    // The editor hands over its own text when it does not parse.
    expect(readEditedDocument('variables: [').problem).toMatch(/does not parse/);
  });

  it('refuses an empty editor rather than removing every variable', () => {
    expect(readEditedDocument('').problem).toMatch(/variables: \[\]/);
    expect(readEditedDocument(undefined).problem).toMatch(/variables: \[\]/);
    expect(readEditedDocument('null').problem).toMatch(/variables: \[\]/);
  });

  it('refuses a document without a list of variables', () => {
    expect(readEditedDocument('{"variable":[]}').problem).toMatch(/variables/);
    expect(readEditedDocument('[]').problem).toMatch(/variables/);
    expect(readEditedDocument('{"variables":{}}').problem).toMatch(/variables/);
  });
});

describe('strandedEntries', () => {
  const dimensions = { environment: ['dev', 'prod'], provider: ['aws'] };

  it('is empty when every entry names declared dimensions and values', () => {
    expect(
      strandedEntries(
        [
          variable('a', [
            { dimensions: {}, value: 'x', priority: 50 },
            { dimensions: { environment: ['prod'], provider: ['aws'] }, value: 'y', priority: 50 },
          ]),
        ],
        dimensions,
      ),
    ).toEqual([]);
  });

  it('names a dimension the group no longer declares', () => {
    expect(
      strandedEntries([variable('a', [{ dimensions: { region: ['eu'] }, value: 'x', priority: 50 }])], dimensions),
    ).toEqual([{ variable: 'a', entry: 1, value: 'x', gone: ['dimension “region”'] }]);
  });

  it('names each value a declared dimension no longer has', () => {
    expect(
      strandedEntries(
        [
          variable('a', [
            { dimensions: {}, value: 'default', priority: 50 },
            { dimensions: { environment: ['prod', 'staging', 'qa'] }, value: 'x', priority: 50 },
          ]),
        ],
        dimensions,
      ),
    ).toEqual([{ variable: 'a', entry: 2, value: 'x', gone: ['environment “staging”', 'environment “qa”'] }]);
  });

  it('orders what is gone by dimension name', () => {
    const stranded = strandedEntries(
      [variable('a', [{ dimensions: { zone: ['1'], environment: ['test'] }, value: 'x', priority: 50 }])],
      dimensions,
    );
    expect(stranded[0].gone).toEqual(['environment “test”', 'dimension “zone”']);
  });

  it('names a stranded secret entry by its secret', () => {
    expect(
      strandedEntries(
        [variable('db_creds', [{ dimensions: { region: ['eu'] }, secret: 'DB_CREDS_2', priority: 50 }])],
        dimensions,
      ),
    ).toEqual([{ variable: 'db_creds', entry: 1, secret: 'DB_CREDS_2', gone: ['dimension “region”'] }]);
  });

  it('copes with variables and entries that are null', () => {
    expect(strandedEntries(null, dimensions)).toEqual([]);
    expect(strandedEntries([variable('a', null)], dimensions)).toEqual([]);
  });
});

describe('refusalProblems', () => {
  it('lists each problem the API joined into one message', () => {
    const detail =
      'the target variables were not saved: target variable "a-b": names may only contain letters, digits and underscores, because each becomes a template variable; ' +
      'target variable "x", entry 2: dimension "env" lists no values, so the entry can never apply; list at least one value or leave the dimension out; ' +
      'target variable "x": entries 1 and 2 tie with different values on (env=prod); give one a higher priority or make one name more dimensions';
    expect(refusalProblems(detail)).toEqual({
      summary: 'The target variables were not saved.',
      problems: [
        'target variable "a-b": names may only contain letters, digits and underscores, because each becomes a template variable',
        'target variable "x", entry 2: dimension "env" lists no values, so the entry can never apply; list at least one value or leave the dimension out',
        'target variable "x": entries 1 and 2 tie with different values on (env=prod); give one a higher priority or make one name more dimensions',
      ],
    });
  });

  it('keeps a message it cannot split as it is', () => {
    expect(refusalProblems('application not found')).toEqual({ summary: 'application not found', problems: [] });
  });

  it('lists what the request did not fit, where the API says so', () => {
    expect(
      refusalProblems('validation failed', [
        { message: 'expected string', location: 'body.variables[0].entries[0].value' },
        { message: 'expected integer' },
      ]),
    ).toEqual({
      summary: 'validation failed',
      problems: ['body.variables[0].entries[0].value: expected string', 'expected integer'],
    });
  });
});

describe('targetVariablesSchema', () => {
  const entrySchema = (schema: any) => schema.properties.variables.items.properties.entries.items;

  it('holds names to the variable-name rule and priority to 0-99', () => {
    const schema: any = targetVariablesSchema();
    expect(schema.required).toEqual(['variables']);
    expect(schema.properties.variables.items.properties.name.pattern).toBe('^[a-zA-Z0-9_]+$');
    expect(entrySchema(schema).properties.priority).toMatchObject({ type: 'integer', minimum: 0, maximum: 99 });
    expect(entrySchema(schema).properties.value.type).toBe('string');
  });

  it('takes a secret name in place of a value, and exactly one of them', () => {
    const entry = entrySchema(targetVariablesSchema());
    expect(entry.properties.secret.type).toBe('string');
    expect(entry.required).toBeUndefined();
    expect(entry.oneOf).toEqual([{ required: ['value'] }, { required: ['secret'] }]);
  });

  it('allows any dimension until the group is known', () => {
    const dims = entrySchema(targetVariablesSchema()).properties.dimensions;
    expect(dims.properties).toBeUndefined();
    expect(dims.additionalProperties).toMatchObject({ type: 'array', items: { type: 'string' } });
  });

  it('offers the group’s dimensions and values once it is known', () => {
    const dims = entrySchema(targetVariablesSchema({ environment: ['dev', 'prod'], provider: null })).properties
      .dimensions;
    expect(dims.additionalProperties).toBe(false);
    expect(dims.properties.environment).toMatchObject({ type: 'array', minItems: 1, items: { enum: ['dev', 'prod'] } });
    expect(dims.properties.provider.items.enum).toEqual([]);
  });
});
