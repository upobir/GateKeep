import { useMemo, useState } from 'react'
import { showHidden } from './hidden.ts'
import { arrayItems } from './json.ts'
import { cellText, type ResultSet } from './sqlResult.ts'

const pageRows = 200

export function SQLTables({ sets }: { sets: ResultSet[] }) {
  return sets.map((set, index) => (
    <section key={index}>
      {sets.length > 1 ? <p className="table-note">Result {index + 1}</p> : null}
      <SQLTable set={set} />
    </section>
  ))
}

function SQLTable({ set }: { set: ResultSet }) {
  const [limit, setLimit] = useState(pageRows)
  const rows = useMemo(() => set.rows.slice(0, limit).map((row) => arrayItems(row) ?? [row]), [set, limit])
  if (set.columns.length === 0) {
    return <p className="table-note">No rows returned</p>
  }
  return (
    <>
      <table className="result-table">
        <thead>
          <tr>
            {set.columns.map((name, index) => (
              <th key={index} scope="col">{showHidden(name)}</th>
            ))}
          </tr>
        </thead>
        <tbody>
          {rows.map((row, index) => (
            <tr key={index}>
              {row.map((value, column) => (
                <Cell key={column} value={value} />
              ))}
            </tr>
          ))}
        </tbody>
      </table>
      <p className="table-note">
        {set.rows.length === 0
          ? 'No rows returned'
          : rows.length < set.rows.length
            ? `Showing ${rows.length} of ${set.rows.length} rows`
            : `${set.rows.length} ${set.rows.length === 1 ? 'row' : 'rows'}`}
        {rows.length < set.rows.length ? (
          <button type="button" className="text" onClick={() => setLimit(limit + pageRows)}>
            Show more
          </button>
        ) : null}
      </p>
    </>
  )
}

function Cell({ value }: { value: string }) {
  const text = cellText(value)
  return text === null ? <td className="null">NULL</td> : <td>{showHidden(text)}</td>
}
