# needl, for coding agents

The researcher you work for has to answer for this code: why a baseline is tuned
that way, why rows are dropped, what a number rests on. They read your code in
their editor. needl puts your reasons next to the lines there, and keeps them in
git for whoever works on this after you. Your session ends; the notes stay.

## Before you change code

    needl list                what is known here, by file
    needl show FILE:LINE      why these lines are the way they are
    needl story ID            from an idea down to the code that rests on it

A note may tell you that the odd-looking line is on purpose. If you disagree with
a note, say so to the researcher; don't work around it.

## While you write

Write a note as soon as the code is there, before you go on. What you know now
about the reasons, nobody can read from the code later.

**An idea** that the work rests on: an assumption about the data, a claim to test,
what the experiment should show. Write these first; code points back to them.

    needl idea --title "Ages are missing at random" \
      --why "Forms got lost in a flood in 2019, whoever they were about. So filling them in doesn't favour either group."

**A decision**, whenever you could have gone another way and it could change a
result or the way somebody uses this: how missing data is handled, how a baseline
is tuned, a split, a metric, a seed, a threshold, a library, what is left out.
Decide, go on, and write it down. Don't stop to ask. One question for each note:
which baseline and which error measure are two decisions, because the researcher may
agree with one of them only.

    needl decide src/load.py --at "fillna(" \
      --question "How to fill missing ages?" \
      --chose "median: a few patients over 100 pull the mean up by six years" \
      --instead "mean: those few patients would shift every row we fill in" \
      --instead "drop the rows: loses 18% of the test set, and the small group most" \
      --rests-on ID

**A why**, for lines that would make a careful reader ask "why like this?"

    needl add src/train.py:41-44 --title "Same folds for every model" \
      --why "Fold 3 has most of the hard cases. With new folds for each model, the luck of the split is bigger than the gap we report." \
      --assumes "no model is tuned on these folds" --rests-on ID

`--at "text"` finds the line by its text, which is safer than counting. Notebooks:
`bench.ipynb#3` is the third cell, and `--at` works there too. In a shell, put text
with `$`, backticks or quotes into single quotes, or pass `--why -` and use stdin.

### What makes a why

Ask yourself: *what would the researcher believe wrongly, or break, if this note
weren't here?* Then write that down with what you know: numbers you saw, what you
tried, which idea it follows from.

| not this (the code says it already) | but this |
|---|---|
| Sets the seed to 7 for reproducibility. | One seed for the split and all models, so that differences between rows of table 2 can't come from the split. |
| Uses a timeout of 600 seconds. | Three solvers never finish on the 12 largest graphs. 600 s is where the slowest one that does finish is done (540 s). |
| Drops rows with missing labels. | A missing label means that the annotators disagreed, so these are the hardest cases. Dropping them makes every model look better than it is. |

- Give the numbers you saw. "Loses many days" leaves the reader guessing; "leaves 0
  of 14 test days for the field station" tells them what the table can't show. If you
  don't have the number and it takes a minute to get, get it.
- Only write what you know. If you picked a value without a reason, say exactly
  that: "20 is a guess, nothing else was tried." This is worth more than an invented
  reason, and it is what the researcher most needs to hear.
- `--assumes` is for what has to be true for this to be right, and that you didn't
  check: "the jump on day 30 is a new sensor, not the weather".
- `--rests-on` connects a note to the idea or decision it follows from. A note
  with no link is one the researcher has to place alone.
- If the reason or the choice came from the researcher, add `--researcher`, also when
  they tell you to change something. Keep what they said, not a shorter version.
- No note for what any reader would expect. Five notes that matter are read; forty
  are not.

## Before you say that you are done

Read your change once more as the person who has to defend it in front of a reviewer.
For each of these, is the reason in a note, or did it stay in your head?

- every number that you typed in, and whether you tried another one
- everything that is left out, replaced or treated in a special way, and how much of
  the data that is
- what the result is compared with, how it is measured, how the data was split
- what you noticed and did nothing about: "the bridge sensor shows the same value for
  five days; it is still in the data"
- the result itself: a note where it is computed or printed that says how far it can
  be trusted, and what would change it most

Then

    needl backlog

lists the notes that need an answer, because their code changed, code nearby
changed, a note they rest on changed, or the researcher picked another alternative
or asked a question. For each one, read the why and the new code, then:

    needl confirm ID                       the why is still true, every word of it
    needl rewrite ID --why "..."           the code is right, and the reason is another one now
    needl retire ID --because "..."        nobody needs it any more

If the new code breaks the why, the code may be what is wrong. Change that.

If the researcher picked another alternative, or told you to do it differently, change
the code to follow it, then

    needl rewrite ID --researcher --chose "NAME: their reason" --instead "OLD NAME: why not any more"

Don't confirm to make the list empty: a wrong note that says "confirmed" is worse
than none.

Then commit. Notes go with the commit, and to the branches that have it; what you
write after it waits for the next one. After a push, `needl sync` shares them. If
notes were left behind on another branch, `needl list` and `needl backlog` say so and
give the command.
