#!/usr/bin/env python
# License: GPLv3 Copyright: 2026, Kovid Goyal <kovid at kovidgoyal.net>

import json
import sys
from collections.abc import Iterable
from typing import NamedTuple

from kitty.conf.types import Definition

definition = Definition(
    '!kittens.choose_from_list',
)

agr = definition.add_group
egr = definition.end_group
map = definition.add_map

# shortcuts {{{
agr('shortcuts', 'Keyboard shortcuts')

map(
    'Move selection up',
    'selection_up --allow-fallback=shifted,ascii ctrl+k selection_up',
)
map(
    'Move selection up',
    'selection_up --allow-fallback=shifted,ascii ctrl+p selection_up',
)
map(
    'Move selection down',
    'selection_down --allow-fallback=shifted,ascii ctrl+j selection_down',
)
map(
    'Move selection down',
    'selection_down --allow-fallback=shifted,ascii ctrl+n selection_down',
)

egr()  # }}}


class ListEntry(NamedTuple):
    id: str  # use a distinct id for each entry
    title: str
    label: str = ''  # label matches take precedence over title matches
    mark: str = ''  # displayed after the title and ignored when searching


def serialize_list(title: str, entries: Iterable[ListEntry], selected: str = '') -> str:
    return json.dumps({'title': title, 'entries': [e._asdict() for e in entries], 'selected': selected})


def main(args: list[str]) -> None:
    raise SystemExit('This should be run as kitten choose-from-list')


help_text = 'Choose an entry by title or label from a list supplied as JSON on STDIN'
usage = ''
OPTIONS = r"""
""".format


if __name__ == '__main__':
    main(sys.argv)
elif __name__ == '__doc__':
    cd = sys.cli_docs  # type: ignore
    cd['usage'] = usage
    cd['options'] = OPTIONS
    cd['help_text'] = help_text
    cd['short_desc'] = help_text
elif __name__ == '__conf__':
    sys.options_definition = definition  # type: ignore
