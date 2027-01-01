// Control characters, text-direction marks and other characters that draw
// nothing. Tab and line breaks are left out.
// oxlint-disable-next-line no-control-regex
const hidden = /[\u0000-\u0008\u000b\u000c\u000e-\u001f\u007f-\u009f\u00ad\u061c\u115f\u1160\u180e\u200b\u200e\u200f\u2028-\u202e\u2060-\u206f\u3164\ufeff\uffa0]|\udb40[\udc00-\udc7f]/g
// Joiners are normal inside emoji and many scripts, but not after ASCII.
// oxlint-disable-next-line no-control-regex
const strayJoiner = /(?<![^\u0000-\u007f])[\u200c\u200d]/g

// showHidden writes invisible characters as \uXXXX, so the text the user
// approves cannot hide or reorder anything.
export function showHidden(text: string) {
  return text.replace(hidden, escape).replace(strayJoiner, escape)
}

function escape(match: string) {
  return match
    .split('')
    .map((unit) => '\\u' + unit.charCodeAt(0).toString(16).padStart(4, '0'))
    .join('')
}
