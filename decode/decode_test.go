package decode

import "testing"

func TestScore(t *testing.T) {
	tests := []struct {
		name     string
		bytes    []byte
		encoding string
		order    string
		want     uint32
		wantErr  bool
	}{
		{"bcd little (tetris style)", []byte{0x34, 0x12, 0x00}, "bcd", "little", 1234, false},
		{"bcd big", []byte{0x00, 0x12, 0x34}, "bcd", "big", 1234, false},
		{"bcd max", []byte{0x99, 0x99, 0x99}, "bcd", "big", 999999, false},
		{"binary little", []byte{0xE8, 0x03}, "binary", "little", 1000, false},
		{"binary big", []byte{0x03, 0xE8}, "binary", "big", 1000, false},
		{"single byte", []byte{0x42}, "binary", "little", 0x42, false},
		{"invalid bcd digit", []byte{0xA0}, "bcd", "little", 0, true},
		{"unknown encoding", []byte{0x01}, "hex", "little", 0, true},
		{"unknown order", []byte{0x01}, "binary", "msb", 0, true},
		{"four byte binary", []byte{0x00, 0x00, 0x12, 0x34}, "binary", "big", 0x1234, false},
		{"digits little", []byte{0x06, 0x05, 0x04}, "digits", "little", 456, false},
		{"digits big", []byte{0x04, 0x05, 0x06}, "digits", "big", 456, false},
		{"digits six bytes little (pacman style)", []byte{0x06, 0x05, 0x04, 0x02, 0x00, 0x00}, "digits", "little", 2456, false},
		{"digits nine max", []byte{9, 9, 9, 9, 9, 9, 9, 9, 9}, "digits", "big", 999999999, false},
		{"digits invalid byte", []byte{0x0A}, "digits", "little", 0, true},
		{"digits too many bytes", []byte{1, 1, 1, 1, 1, 1, 1, 1, 1, 1}, "digits", "big", 0, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := Score(tt.bytes, tt.encoding, tt.order)
			if (err != nil) != tt.wantErr {
				t.Fatalf("Score() error = %v, wantErr %v", err, tt.wantErr)
			}
			if got != tt.want {
				t.Errorf("Score() = %d, want %d", got, tt.want)
			}
		})
	}
}
