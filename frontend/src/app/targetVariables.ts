import type {
  ReplaceTargetVariablesRequestModel,
  TargetVariableResponseModel,
  TargetVariablesResponseModel,
} from '../generated/src/models';

/**
 * The Variables tab edits an application's target variables as one
 * document, in JSON or YAML by the editor's toggle. See Target Variable in backend/CONTEXT.md.
 *
 * The document is the API's own body, `variables:` at the top, rather than
 * just the list under it. It costs one line and one level of indentation, and
 * in return what is in the editor can be pasted into a request to the API, and
 * what the API answers pasted back, unchanged. It also makes removing every
 * variable something written down, `variables: []`, rather than what an empty
 * editor happens to mean.
 */

type Dimensions = { [dimension: string]: Array<string> | null };

/** The saved target variables as the editor's text, JSON. */
export function editorText(saved: TargetVariablesResponseModel | undefined): string {
  return JSON.stringify({ variables: saved?.variables ?? [] }, null, 2);
}

export type EditedDocument =
  | { document: ReplaceTargetVariablesRequestModel; problem?: undefined }
  | { document?: undefined; problem: string };

/**
 * The editor's text as the document to save, or why it cannot be sent.
 *
 * Only the shape that decides what a save means is checked here: that there
 * is a list of variables. Everything inside it is the schema's and the API's
 * to judge, and the API says precisely what it refuses.
 */
export function readEditedDocument(text: string | undefined): EditedDocument {
  const empty = 'The document is empty. To remove every target variable, write “variables: []”.';
  if (text === undefined || text.trim() === '') return { problem: empty };

  let parsed: unknown;
  try {
    parsed = JSON.parse(text);
  } catch {
    // The editor passes its own text on when it does not parse.
    return { problem: 'The document does not parse. The editor marks where.' };
  }
  if (parsed === null || parsed === undefined) return { problem: empty };
  if (typeof parsed !== 'object' || !Array.isArray((parsed as { variables?: unknown }).variables)) {
    return { problem: 'The document needs a list under “variables”, even if it is an empty one: “variables: []”.' };
  }
  return { document: parsed as ReplaceTargetVariablesRequestModel };
}

/** An entry naming a dimension or value its application's dimension group no longer declares. */
export interface StrandedEntry {
  variable: string;
  /** 1-based, the way the API numbers entries. */
  entry: number;
  /** The entry's literal value; absent for a secret entry. */
  value?: string;
  /** The secret a secret entry names; absent for a literal entry. */
  secret?: string;
  /** What the entry names that is gone, as “dimension “region”” or “environment “staging””. */
  gone: string[];
}

/**
 * The saved entries that name a dimension, or a value of one, the dimension
 * group does not declare. Saving such an entry is refused, so these are left
 * by a later edit of the group or a reassignment of the application. They
 * match no deploy target, and the document cannot be saved again until they
 * are changed or removed.
 */
export function strandedEntries(
  variables: TargetVariableResponseModel[] | null | undefined,
  dimensions: Dimensions,
): StrandedEntry[] {
  const stranded: StrandedEntry[] = [];
  for (const variable of variables ?? []) {
    (variable.entries ?? []).forEach((entry, i) => {
      const gone: string[] = [];
      for (const name of Object.keys(entry.dimensions ?? {}).sort()) {
        if (!(name in dimensions)) {
          gone.push(`dimension “${name}”`);
          continue;
        }
        const declared = dimensions[name] ?? [];
        for (const value of entry.dimensions[name] ?? []) {
          if (!declared.includes(value)) gone.push(`${name} “${value}”`);
        }
      }
      if (gone.length === 0) return;
      const given = entry.secret !== undefined && entry.secret !== null ? { secret: entry.secret } : { value: entry.value };
      stranded.push({ variable: variable.name, entry: i + 1, ...given, gone });
    });
  }
  return stranded;
}

/** A cause the API lists for refusing a request that does not fit its schema. */
export interface RefusalCause {
  message?: string;
  location?: string;
}

/**
 * A refused save, as a headline and the problems under it.
 *
 * The API names every problem with the document in one message, joined with
 * "; ". A problem can itself contain "; " (before a hint), but each one starts
 * by naming its target variable, so the message is split only where the next
 * one does. A request that does not fit the API's schema at all is refused
 * with a list of causes instead, which are shown the same way.
 */
export function refusalProblems(
  detail: string,
  causes: RefusalCause[] = [],
): { summary: string; problems: string[] } {
  const prefix = 'the target variables were not saved: ';
  if (detail.startsWith(prefix)) {
    return {
      summary: 'The target variables were not saved.',
      problems: detail.slice(prefix.length).split(/; (?=target variable ")/),
    };
  }
  return {
    summary: detail,
    problems: causes
      .filter((cause) => cause.message)
      .map((cause) => (cause.location ? `${cause.location}: ${cause.message}` : cause.message!)),
  };
}

/**
 * The JSON schema the editor checks and completes the document against. The
 * same rules the API holds a save to, where a schema can say them. Given the
 * application's dimension group, it offers that group's dimensions and values
 * and marks any other; without it, any dimension goes.
 */
export function targetVariablesSchema(dimensions?: Dimensions): object {
  const dimensionsSchema = dimensions
    ? {
        type: 'object',
        description: 'The deploy targets this entry applies to: for each dimension named, the values it applies to. A dimension not named matches anything, so an entry naming none is the default.',
        properties: Object.fromEntries(
          Object.entries(dimensions).map(([name, values]) => [
            name,
            { type: 'array', minItems: 1, uniqueItems: true, items: { type: 'string', enum: values ?? [] } },
          ]),
        ),
        additionalProperties: false,
      }
    : {
        type: 'object',
        description: 'The deploy targets this entry applies to: for each dimension named, the values it applies to. A dimension not named matches anything, so an entry naming none is the default.',
        additionalProperties: { type: 'array', minItems: 1, items: { type: 'string' } },
      };

  return {
    $schema: 'http://json-schema.org/draft-07/schema#',
    type: 'object',
    required: ['variables'],
    additionalProperties: false,
    properties: {
      variables: {
        type: 'array',
        description: 'Every target variable the application has. Variables left out are removed when saved.',
        items: {
          type: 'object',
          required: ['name'],
          additionalProperties: false,
          properties: {
            name: {
              type: 'string',
              pattern: '^[a-zA-Z0-9_]+$',
              description: 'Read by steps as {{ vars.NAME }}. Letters, digits and underscores only, unique within the application.',
            },
            entries: {
              type: 'array',
              description: 'The variable’s values and the deploy targets each applies to.',
              items: {
                type: 'object',
                // An entry holds a literal or names a secret, never both. A
                // target variable's entries are all one kind, which the API
                // checks: a schema cannot say it across entries.
                oneOf: [{ required: ['value'] }, { required: ['secret'] }],
                additionalProperties: false,
                properties: {
                  dimensions: dimensionsSchema,
                  value: { type: 'string', description: 'The value, a literal string. Quote anything YAML would read as a number or a boolean. Give either value or secret.' },
                  secret: {
                    type: 'string',
                    description: 'The name of a secret the application can see, at its own, its application group’s or the organization’s scope. A step reading the variable gets the secret, resolved and masked as {{ secrets.NAME }} is. Give either value or secret; a variable’s entries are all values or all secrets.',
                  },
                  priority: {
                    type: 'integer',
                    minimum: 0,
                    maximum: 99,
                    default: 50,
                    description: 'For a deploy target, the entry with the highest priority applies, and among those the one naming the most dimensions. Default 50.',
                  },
                },
              },
            },
          },
        },
      },
    },
  };
}
