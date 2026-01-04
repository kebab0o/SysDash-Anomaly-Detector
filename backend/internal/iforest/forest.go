package iforest

import (
	"math"
	"math/rand"
)

type Forest struct {
	trees []*node
	n     int
}

type node struct {
	feature int
	split   float64
	left    *node
	right   *node
	isLeaf  bool
	size    int
	depth   int
}

func NewForest(trees int, data [][7]float64, seed int64) *Forest {
	if trees <= 0 {
		trees = 100
	}
	rng := rand.New(rand.NewSource(seed))
	f := &Forest{trees: make([]*node, 0, trees), n: len(data)}
	if len(data) == 0 {
		return f
	}
	maxDepth := int(math.Ceil(math.Log2(float64(len(data) + 1))))
	if maxDepth < 3 {
		maxDepth = 3
	}
	for i := 0; i < trees; i++ {
		// bootstrap sample with replacement
		sample := make([][7]float64, len(data))
		for j := range sample {
			sample[j] = data[rng.Intn(len(data))]
		}
		f.trees = append(f.trees, buildTree(sample, 0, maxDepth, rng))
	}
	return f
}

func (f *Forest) Score(x [7]float64) float64 {
	if f == nil || len(f.trees) == 0 || f.n <= 1 {
		return 0
	}
	var sum float64
	for _, t := range f.trees {
		sum += pathLength(t, x)
	}
	h := sum / float64(len(f.trees))
	cn := cFactor(f.n)
	if cn <= 0 {
		return 0
	}
	// standard iForest score
	return math.Pow(2, -h/cn)
}

func buildTree(data [][7]float64, depth, maxDepth int, rng *rand.Rand) *node {
	if depth >= maxDepth || len(data) <= 1 {
		return &node{isLeaf: true, size: len(data), depth: depth}
	}
	feature := rng.Intn(7)
	minV, maxV := data[0][feature], data[0][feature]
	for i := 1; i < len(data); i++ {
		v := data[i][feature]
		if v < minV {
			minV = v
		}
		if v > maxV {
			maxV = v
		}
	}
	if minV == maxV {
		return &node{isLeaf: true, size: len(data), depth: depth}
	}
	split := minV + rng.Float64()*(maxV-minV)
	left := make([][7]float64, 0, len(data)/2)
	right := make([][7]float64, 0, len(data)/2)
	for _, row := range data {
		if row[feature] < split {
			left = append(left, row)
		} else {
			right = append(right, row)
		}
	}
	if len(left) == 0 || len(right) == 0 {
		return &node{isLeaf: true, size: len(data), depth: depth}
	}
	return &node{
		feature: feature,
		split:   split,
		left:    buildTree(left, depth+1, maxDepth, rng),
		right:   buildTree(right, depth+1, maxDepth, rng),
		depth:   depth,
	}
}

func pathLength(n *node, x [7]float64) float64 {
	if n == nil {
		return 0
	}
	if n.isLeaf {
		return float64(n.depth) + cFactor(n.size)
	}
	if x[n.feature] < n.split {
		return pathLength(n.left, x)
	}
	return pathLength(n.right, x)
}

func cFactor(n int) float64 {
	// average path length of unsuccessful search in BST
	if n <= 1 {
		return 0
	}
	return 2*harmonic(float64(n-1)) - 2*(float64(n-1))/float64(n)
}

func harmonic(n float64) float64 {
	// H(n) approx
	return math.Log(n) + 0.5772156649
}
