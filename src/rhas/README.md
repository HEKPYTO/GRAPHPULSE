# rhas

`Distance` compares two maps over integer bin indices. It returns the smallest
epsilon such that every domain point has a matching value inside its real-valued
delta neighborhood, with additive slack eta. Missing bin keys mean zero. The
comparison is symmetric and returns positive infinity when no epsilon works.
