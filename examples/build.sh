#!/bin/sh
# Builds the example as a real git repository, because that is where notes live:
#
#     sh examples/build.sh [FOLDER]        (default: ./needl-example)
#
# It is a small study: how many days will a patient stay in hospital, and does a
# linear model beat a simple average? The patients are invented; every number in
# the notes was measured with this code.
set -eu
here=$(cd "$(dirname "$0")" && pwd)
to=${1:-needl-example}
needl=${NEEDL:-needl}
command -v "$needl" >/dev/null || { echo "needl isn't on the PATH; set NEEDL to where it is" >&2; exit 1; }
[ ! -e "$to" ] || { echo "$to exists already" >&2; exit 1; }
mkdir -p "$to"
cd "$to"
git init -q -b main
git config user.name >/dev/null || git config user.name "Ada"
git config user.email >/dev/null || git config user.email "ada@example.org"
export NEEDL_AGENT=agent

# note COMMAND ...  runs needl and prints only the id of the note
note() { "$needl" "$@" --json | sed -n 's/^  "id": "\(.*\)",$/\1/p'; }
commit() { git add -A; git commit -q -m "$1"; }

# ---- the data

cp "$here/stay/make_data.py" "$here/stay/patients.csv" "$here/stay/data.py" .
printf '__pycache__/\n' > .gitignore

goal=$(note idea --researcher --title "A linear model is enough" \
  --why 'The hospital wants to plan beds a week ahead and has to explain every number to the wards. A model that is a little worse but can be read is worth more to them than a better one that cannot. So the question is only whether a linear model beats what the wards do by hand today.')
random=$(note idea --title "Ages are missing at random" \
  --why 'Ages got lost when forms were typed in, whoever they were about. The data agrees: the 63 patients without an age stay 11.3 days on average, and so do the other 237.' \
  --assumes "the three wards lost their forms equally often; nobody has checked that")
fill=$(note decide data.py --at "r[\"age\"] = float" \
  --title "Missing ages get the median" \
  --question "What to do with the 63 patients whose age is missing?" \
  --chose "median: 23 patients over 90 pull the mean up to 50, while half of all patients are 46 or younger. For ridge it makes no difference (1.87 days off with both), so the one that describes a usual patient wins" \
  --instead "mean: describes nobody here: too old for most, too young for the group over 90" \
  --instead "leave them out: the error drops to 1.75 days, but only because the hard patients are gone. The hospital can't leave them out either" \
  --rests-on "$random")
commit "Load the patients"

# ---- the models

cp "$here/stay/models.py" .
base=$(note decide models.py --at "class WardMean" --to "return self.days.get" \
  --title "The baseline is what the wards do today" \
  --question "What does the model have to beat?" \
  --chose "average per ward and severity: this is how the wards estimate a stay now, so beating it means something to them" \
  --instead "average of all patients: too easy. It is 2.84 days off, against 2.44 for this one, and would make ridge look twice as good as it is" \
  --instead "the nurse's own estimate: the best comparison, but nobody wrote those down" \
  --rests-on "$goal")
note add models.py --at "(i == j) * self.penalty" --title "Without a penalty this can't be solved" \
  --why 'A patient is always in exactly one ward, so the three ward columns add up to 1 and any weight can be moved between them. With penalty 0 `solve` divides by zero. The penalty is there for this, not to fight overfitting: anything from 0.1 to 10 gives the same error.' \
  --rests-on "$goal" >/dev/null
commit "Baseline and ridge"

# ---- the evaluation

cp "$here/stay/evaluate.py" .
same=$(note add evaluate.py --at "random.Random(SEED)" --title "Both models see the same folds" \
  --why 'The luck of the split is bigger than what we want to see: the baseline is 2.1 days off in the easiest fold and 3.0 in the hardest, while the two models are 0.6 apart. With the same folds for both, that luck cancels out.' \
  --assumes "nothing is tuned on these folds" --rests-on "$goal")
metric=$(note decide evaluate.py --at "abs(fitted.predict" \
  --title "Errors are counted in days, not squared" \
  --question "How to measure the error?" \
  --chose "mean absolute error: reads as days, which is what the wards plan in, and one odd patient counts once" \
  --instead "squared error: 8 patients waited for a place in a home and stayed over 25 days. The 9 worst patients would make up 84% of the error, so it would mostly measure those" \
  --instead "median error: ignores these 8 completely, but their beds are taken too" \
  --rests-on "$goal")
commit "Compare both with the same folds"

# ---- the notebook

cp "$here/stay/bench.ipynb" .
note add bench.ipynb --at "for penalty in" --title "This loop doesn't choose the penalty" \
  --why 'It shows that the choice hardly matters. If somebody took the best value from here, ridge would be tuned on the folds it is judged on, and the baseline would not.' \
  --rests-on "$same" >/dev/null
note add bench.ipynb --at '> 25]' --title "25 days separates those who wait for a home" \
  --why 'There is a gap in the data: nobody stays between 19.4 and 26.2 days. The 8 above it waited for a place in a home, which has nothing to do with how ill they were, and no column says so.' \
  --rests-on "$metric" >/dev/null
commit "First look at the errors"

# ---- a branch where the metric was decided differently

git checkout -q -b median-error
sed -i.bak -e 's/^from statistics import mean$/from statistics import mean, median/' \
  -e 's/errors.append(mean(abs/errors.append(median(abs/' evaluate.py
rm evaluate.py.bak
"$needl" rewrite "$metric" --title "Half of the patients are predicted better than this" \
  --chose "median error: the wards asked how far off a usual patient is. The 8 who wait for a home are planned by hand anyway" \
  --instead "mean absolute error: without those 8 patients it is 1.17 days instead of 1.87, so they are a third of it" \
  --rests-on "$goal" >/dev/null
"$needl" backlog --json >/dev/null || for id in $("$needl" backlog --json | sed -n 's/^      "id": "\(.*\)",$/\1/p'); do
  "$needl" confirm "$id" --because "read again for the median error" >/dev/null
done
commit "Judge by the median error"
git checkout -q main

"$needl" list
cat <<END

The example is in $(pwd). Some things to try there:
  open data.py in your editor and look at the line that fills in missing ages
  change \`median\` to \`mean\` in data.py, and see what the editor and \`needl backlog\` say
  needl story $goal
  git checkout median-error, and look at the error in evaluate.py again
END
