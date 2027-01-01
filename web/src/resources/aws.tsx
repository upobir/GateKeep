import type { ResourceDetails, ResourceValues } from './registry.ts'
import { jsonResult, plainText, rawJSON } from './views.tsx'

export const awsCliPlugin = {
  type: 'aws',
  label: 'AWS (CLI)',
  View({ config }: ResourceDetails) {
    return <>
      <div className="detail-field"><dt>Credentials</dt><dd className="secret-mask">••••••••</dd></div>
      <div className="detail-field"><dt>Region</dt><dd>{config.region || 'Set per command'}</dd></div>
      <div className="detail-field"><dt>AWS CLI path</dt><dd>{config.cliPath || 'Not configured'}</dd></div>
    </>
  },
  Form({ config, secrets, savedSecrets, onConfig, onSecret }: ResourceValues) {
    return <>
      {[
        { name: 'accessKeyId', label: 'Access key ID', required: true },
        { name: 'secretAccessKey', label: 'Secret access key', required: true },
        { name: 'sessionToken', label: 'Session token (optional)', required: false },
      ].map(({ name, label, required }) => <label key={name}>
        {label}
        <input type="password" autoComplete="off" value={secrets[name] ?? ''}
          required={required && !savedSecrets}
          onChange={(event) => onSecret(name, event.target.value)} />
      </label>)}
      <label>
        Region (optional)
        <input value={config.region ?? ''} placeholder="us-east-1"
          onChange={(event) => onConfig('region', event.target.value)} />
      </label>
      <label>
        AWS CLI path
        <input required value={config.cliPath ?? ''} placeholder="/opt/homebrew/bin/aws"
          onChange={(event) => onConfig('cliPath', event.target.value)} />
      </label>
      <p>Full path to the AWS CLI executable. Find it with <code>command -v aws</code> in Terminal. Local AWS profiles are not used.</p>
    </>
  },
  commandViews: [{ id: 'command', label: 'Command line', render: commandLine }, rawJSON],
  resultViews: [plainText, jsonResult],
}

function quoteArgument(arg: string): string {
  if (/^[A-Za-z0-9_./:=@,-]+$/.test(arg)) {
    return arg
  }
  if (arg.includes("'")) {
    return '"' + arg.replace(/["\\$`]/g, '\\$&') + '"'
  }
  return "'" + arg + "'"
}

// commandLine returns null unless the command is an array of strings.
function commandLine(command: string) {
  try {
    const args: unknown = JSON.parse(command)
    if (Array.isArray(args) && args.length >= 2 && args.every((arg) => typeof arg === 'string')) {
      const lines: string[][] = [['aws']]
      for (const arg of args) {
        if (arg.startsWith('--')) {
          lines.push([])
        }
        lines[lines.length - 1].push(quoteArgument(arg))
      }
      return lines.map((line, index) => (index === 0 ? '' : '  ') + line.join(' ')).join(' \\\n')
    }
  } catch { /* Raw shows malformed commands. */ }
  return null
}
