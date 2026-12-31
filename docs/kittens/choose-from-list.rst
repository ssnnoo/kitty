Choose from a list
====================

.. only:: man

    Overview
    --------------

.. versionadded:: 1.0.0

Type a few letters of an entry's title to find it in the list. You can use
the kitten in your own scripts (see :ref:`choose_from_list_scripts`).
|kitty| uses it to let you choose a tab.

:ac:`find_tab`
    Switch to a tab in any OS window. The current tab comes first, followed
    by the other tabs in order of most recent use. The previous tab is
    already selected, so you can press :kbd:`Enter` to switch back to it.

    There is no default shortcut. To use F1, add this to :file:`kitty.conf`::

        map f1 find_tab


Searching
-----------

The letters you type must occur in the same order in the title, but need
not be next to one another. For example, ``ktd`` matches ``kitty docs``.
The kitten ignores case, highlights the matching characters and selects
the best match.

An entry can also have a label before its title, such as a number.
An exact label match comes first, followed by labels that start with what
you typed, then by matching titles. For example, type :kbd:`3` and press
:kbd:`Enter` to choose the entry numbered 3.


Keyboard controls
-------------------

.. list-table::
    :widths: auto
    :header-rows: 1

    * - Key
      - Action
    * - Any text
      - Filter the list
    * - :kbd:`Enter`
      - Choose the selected entry
    * - :kbd:`Escape`
      - Clear the search or, if it is empty, close the list
    * - :kbd:`Up` / :kbd:`Ctrl+K` / :kbd:`Ctrl+P`
      - Move selection up
    * - :kbd:`Down` / :kbd:`Ctrl+J` / :kbd:`Ctrl+N`
      - Move selection down
    * - :kbd:`Page Up`
      - Move selection up by a page
    * - :kbd:`Page Down`
      - Move selection down by a page
    * - :kbd:`Home`
      - Jump to the first entry
    * - :kbd:`End`
      - Jump to the last entry
    * - :kbd:`Backspace`
      - Delete the last character from the search
    * - Left click
      - Choose the entry under the mouse pointer


.. _choose_from_list_scripts:

Using it in scripts
------------------------

The kitten reads a JSON object from STDIN. For example, to switch to a git
branch:

.. code-block:: sh

    branch=$(git branch --format='%(refname:short)' |
        jq -Rn '{title: "Choose a branch", entries: [inputs | {id: ., title: .}]}' |
        kitten choose-from-list | jq -r .id)
    [ -n "$branch" ] && git switch "$branch"

The input object has the following fields:

``entries``
    An array of entries, described below.

``title``
    Optional text shown in the search bar when the search is empty and used
    as the window title.

``selected``
    The ``id`` of the entry to select when the list opens and whenever you
    clear the search. Defaults to the first entry.

Each entry is a JSON object with the following string fields:

``id``
    A unique identifier for the entry. It is not displayed.

``title``
    The text to display and search.

``label``
    An optional label, such as a number, that you can type to find the
    entry. It appears before the title.

``mark``
    Optional text shown in parentheses after the title. The kitten ignores
    it when searching.

The kitten writes a JSON object containing only the chosen entry's ``id``
to STDOUT, for example ``{"id": "main"}``. If you cancel, nothing is
written to STDOUT and the exit status is still zero.


Configuration
------------------------

To change the shortcuts for moving up and down the list, add your mappings
to :file:`choose-from-list.conf` in your :ref:`kitty config folder <confloc>`.


.. include:: /generated/conf-kitten-choose_from_list.rst
