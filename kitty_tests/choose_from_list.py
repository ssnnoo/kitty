#!/usr/bin/env python
# License: GPLv3 Copyright: 2026, Kovid Goyal <kovid at kovidgoyal.net>

import json
import os
import tempfile
from types import SimpleNamespace
from unittest.mock import patch

from kittens.choose_from_list.main import ListEntry, serialize_list
from kitty.boss import Boss
from kitty.constants import kitten_exe

from .base import PTY, BaseTest


class Tab:
    def __init__(self, tab_id, *last_focused_at):
        self.id = tab_id
        self.effective_title = f'tab {tab_id}'
        self.windows = [SimpleNamespace(last_focused_at=x, tabref=lambda: self) for x in last_focused_at]
        self.active_window = self.windows[0]

    def __iter__(self):
        return iter(self.windows)


class TabManager(tuple):
    def tab_for_id(self, tab_id):
        return next((t for t in self if t.id == tab_id), None)


class TestChooseFromList(BaseTest):
    def test_find_tab(self):
        self.set_options()
        boss = Boss.__new__(Boss)
        current, *others = tabs = Tab(1, 5), Tab(2, 0, 9), Tab(3, 0), Tab(4, 7)
        boss.os_window_map = {1: TabManager(tabs[:3]), 2: TabManager(tabs[3:])}
        boss.window_for_dispatch = current.active_window
        with patch.object(boss, 'choose_from_list') as choose, patch.object(boss, 'set_active_window') as activate:
            boss.find_tab()
            entries, chosen = choose.call_args.args[1:]
            self.ae(
                entries,
                [ListEntry('1', 'tab 1', '1', 'current'), ListEntry('2', 'tab 2', '2'), ListEntry('4', 'tab 4', '3'), ListEntry('3', 'tab 3', '4')],
            )
            self.ae(choose.call_args.kwargs['selected'], '2')
            chosen(None)
            chosen('7')  # simulate a tab closing while the list is open
            activate.assert_not_called()
            chosen('4')
            activate.assert_called_once_with(others[-1].active_window, switch_os_window_if_needed=True)

    def test_choose_from_list_callback(self):
        self.set_options()
        boss = Boss.__new__(Boss)
        for data, expected in (({'id': 'x'}, 'x'), (None, None)):
            results = []
            with self.subTest(data=data), patch.object(boss, 'run_kitten_with_metadata') as run:
                boss.choose_from_list('title', (ListEntry('x', 'y'),), results.append)
                self.ae(run.call_args.args, ('choose-from-list',))
                if data is not None:
                    run.call_args.kwargs['custom_callback'](data, 1, boss)
                self.ae(results, [])  # wait for the list to close before calling the callback
                run.call_args.kwargs['action_on_removal'](1, boss)
                self.ae(results, [expected])

    def run_kitten(self, conf='', wait=True):
        tdir = os.path.realpath(tempfile.mkdtemp())
        self.addCleanup(self.rmtree_ignoring_errors, tdir)
        with open(os.path.join(tdir, 'choose-from-list.conf'), 'w') as f:
            f.write(conf)
        r, w = os.pipe()
        with open(w, 'w') as f:
            f.write(serialize_list('Pick one', (ListEntry('a', 'first', '1', 'current'), ListEntry('b', 'second', '2'), ListEntry('c', 'third 1', '3')), 'b'))
        pty = PTY([kitten_exe(), 'choose-from-list'], stdin_fd=r, env={'KITTY_CONFIG_DIRECTORY': tdir})
        if wait:
            pty.wait_till(lambda: 'third' in pty.screen_contents())
        return pty

    def result_of(self, pty):
        pty.wait_till_child_exits(require_exit_code=0)
        return json.loads(pty.received_bytes[pty.received_bytes.rindex(b'{') :])['id'] if b'"id"' in pty.received_bytes else None

    def test_choose_from_list_kitten(self):
        down, enter, esc, ctrl_t = '\x1b[B', '\x1b[13u', '\x1b[27u', '\x1b[116;5u'
        for keys, expected, conf in (
            (enter, 'b', ''),
            (ctrl_t + enter, 'c', 'map ctrl+t selection_down'),
            (down + enter, 'a', 'map down selection_up'),
            ('fst' + enter, 'a', ''),
            ('1' + enter, 'a', ''),
            ('fst' + esc + enter, 'b', ''),
            (esc, None, ''),
        ):
            with self.subTest(keys=keys, conf=conf), self.run_kitten(conf) as pty:
                self.assertIn('1  first (current)', pty.screen_contents())
                self.assertTrue(pty.screen.in_bracketed_paste_mode)
                pty.write_to_child(keys)
                self.ae(self.result_of(pty), expected)
        # Keys pressed before the kitten is ready arrive as plain text
        for keys, expected in (('\r', 'b'), ('fst\r', 'a')):
            with self.subTest(early_keys=keys), self.run_kitten(wait=False) as pty:
                pty.write_to_child(keys)
                self.ae(self.result_of(pty), expected)
