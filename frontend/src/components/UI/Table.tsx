import React, { useState } from 'react';

export const Table: React.FC<{ children: React.ReactNode; className?: string }> = ({ children, className = '' }) => (
    <div className={`overflow-x-auto ${className}`}>
        <table className="min-w-full divide-y divide-line">
            {children}
        </table>
    </div>
);

export const Thead: React.FC<{ children: React.ReactNode }> = ({ children }) => (
    <thead className="bg-head">
        {children}
    </thead>
);

export const Tbody: React.FC<{ children: React.ReactNode }> = ({ children }) => (
    <tbody className="bg-panel divide-y divide-line-soft">
        {children}
    </tbody>
);

export const Tr: React.FC<{ children: React.ReactNode; className?: string; onClick?: () => void }> = ({ children, className = '', onClick }) => (
    <tr
        className={`transition-colors hover:bg-row-alt ${onClick ? 'cursor-pointer' : ''} ${className}`}
        onClick={onClick}
    >
        {children}
    </tr>
);

export type SortDirection = 'asc' | 'desc';

/** What a sortable table knows: which column, which way, and how to change it. */
export interface Sort {
    column: string;
    direction: SortDirection;
    toggle: (column: string) => void;
}

/**
 * Sorts rows by one column, and hands back the state a `Th` needs to render
 * itself as a sortable header.
 *
 * `columns` is in display order and its first entry is the default sort, which
 * is why the caller passes the list rather than just the accessor. `valueOf`
 * returns the text to compare for one row and column, so a caller with nested
 * or formatted data decides what sorting means rather than this hook guessing.
 */
export function useSortedRows<T>(
    rows: T[],
    columns: string[],
    valueOf: (row: T, column: string) => string
): { rows: T[]; sort: Sort } {
    const [chosen, setChosen] = useState<string>('');
    const [direction, setDirection] = useState<SortDirection>('asc');

    // Columns usually arrive after the first render, because they come from the
    // same request as the rows. Falling back to the first column rather than
    // seeding state with it means the default applies whenever the columns
    // land, and survives them changing underneath.
    const column = chosen && columns.includes(chosen) ? chosen : (columns[0] ?? '');

    // Clicking the column you are already sorted by reverses it; clicking
    // another starts that one ascending, which is what every table does.
    // `chosen` is written either way: without that, reversing the column that
    // happens to be the default leaves `chosen` empty, and the reversal would
    // carry over to whatever became the default next.
    const toggle = (next: string) => {
        const reversing = next === column;
        setChosen(next);
        setDirection(reversing && direction === 'asc' ? 'desc' : 'asc');
    };

    // Sorted on every render rather than memoised. These tables are tens of
    // rows, and a memo would have to trust `valueOf` never to close over
    // anything, which is not a promise a shared component should extract from
    // its callers.
    const order = direction === 'asc' ? 1 : -1;
    // Array.prototype.sort is stable, so rows that tie keep the order they
    // arrived in, which for combinations is the order the API declared.
    const sorted = column
        ? [...rows].sort(
              (a, b) => order * valueOf(a, column).localeCompare(valueOf(b, column), undefined, { numeric: true })
          )
        : rows;

    return { rows: sorted, sort: { column, direction, toggle } };
}

export const Th: React.FC<{
    children?: React.ReactNode;
    className?: string;
    align?: 'left' | 'right' | 'center';
    /** Pass both to make this header sort the table. */
    sort?: Sort;
    column?: string;
}> = ({ children, className = '', align = 'left', sort, column }) => {
    const base = `px-4 py-2 text-${align} font-mono text-ui-2xs font-normal uppercase text-muted`;

    if (!sort || !column) {
        return <th scope="col" className={`${base} ${className}`}>{children}</th>;
    }

    const active = sort.column === column;
    return (
        <th scope="col" className={`${base} ${className}`}>
            <button
                type="button"
                onClick={() => sort.toggle(column)}
                className={`group inline-flex items-center gap-1 uppercase transition-colors ${
                    active ? 'text-dim' : 'hover:text-dim'
                }`}
                aria-label={`Sort by ${column}`}
            >
                {children}
                <span className={active ? 'text-dim' : 'text-faintest group-hover:text-faint'}>
                    {active && sort.direction === 'desc' ? '▼' : '▲'}
                </span>
            </button>
        </th>
    );
};

export const Td: React.FC<{ children: React.ReactNode; className?: string; align?: 'left' | 'right' | 'center'; colSpan?: number }> = ({
    children,
    className = '',
    align = 'left',
    colSpan
}) => (
    <td
        className={`px-4 py-2.5 whitespace-nowrap text-ui text-dim text-${align} ${className}`}
        colSpan={colSpan}
    >
        {children}
    </td>
);
