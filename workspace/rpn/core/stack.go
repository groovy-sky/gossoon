package core

import "errors"

type Stack struct {
	data []int
}

func NewStack() *Stack {
	return &Stack{data: make([]int, 0)}
}

func (s *Stack) Push(val int) {
	s.data = append(s.data, val)
}

func (s *Stack) Pop() (int, error) {
	if s.Len() == 0 {
		return 0, errors.New("stack underflow")
	}
	index := len(s.data) - 1
	val := s.data[index]
	s.data = s.data[:index]
	return val, nil
}

func (s *Stack) Len() int {
	return len(s.data)
}
