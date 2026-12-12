package secure

import (
	"bytes"
	"github.com/google/uuid"
	"testing"
)

func TestSealBindsIdentityAndUsesFreshNonces(t *testing.T) {
	key := bytes.Repeat([]byte{7}, 32)
	id := Identity{Owner: "user-1", ManagerID: uuid.New(), Generation: uuid.New(), Field: "access"}
	a, err := Seal(key, id, []byte("secret"))
	if err != nil {
		t.Fatal(err)
	}
	b, err := Seal(key, id, []byte("secret"))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(a, b) {
		t.Fatal("seals reused nonce")
	}
	if _, err := Open(key, id, a); err != nil {
		t.Fatal(err)
	}
	wrong := id
	wrong.Owner = "user-2"
	if _, err := Open(key, wrong, a); err == nil {
		t.Fatal("opened ciphertext for another identity")
	}
	if _, err := Open(bytes.Repeat([]byte{8}, 32), id, a); err == nil {
		t.Fatal("opened ciphertext with wrong key")
	}
	a[len(a)-1] ^= 1
	if _, err := Open(key, id, a); err == nil {
		t.Fatal("opened changed ciphertext")
	}
}
