package crdt

import (
	"bytes"
	"testing"
)

// In Yjs a YXmlText is a YText (class YXmlText extends YText) and a
// YXmlElement is a YXmlFragment: one object each. The Go types embed the type
// they extend, so a promoted method runs with the embedded pointer as its
// receiver. These tests pin that a local edit through such a method still
// records the outer type as the parent, as an item decoded from the wire does.

func rootXMLText(t *testing.T, doc *Doc) *YXmlText {
	t.Helper()
	st, err := doc.Get("content", func() SharedType { return NewYXmlText() })
	if err != nil {
		t.Fatal(err)
	}
	return st.(*YXmlText)
}

// yjs@13.6.31, clientID 1:
//
//	const root = doc.get('content', Y.XmlText)
//	root.insert(0, 'hi'); root.setAttribute('type', 'p')
//
// The first item of each run has no origin, so its parent is written by root
// name. With the embedded YText as parent, findRootTypeKey found no entry in
// doc.share and wrote "".
func TestRootXmlTextEditEncodesRootName(t *testing.T) {
	wantV1 := []byte{1, 2, 1, 0, 4, 1, 7, 99, 111, 110, 116, 101, 110, 116, 2, 104, 105, 40, 1, 7, 99, 111, 110,
		116, 101, 110, 116, 4, 116, 121, 112, 101, 1, 119, 1, 112, 0}
	wantV2 := []byte{0, 0, 1, 1, 0, 0, 3, 4, 0, 40, 25, 20, 99, 111, 110, 116, 101, 110, 116, 104, 105, 99, 111,
		110, 116, 101, 110, 116, 116, 121, 112, 101, 7, 2, 7, 4, 1, 1, 0, 1, 1, 1, 2, 0, 119, 1, 112, 0}

	doc := NewDoc("guid", WithClientID(1))
	root := rootXMLText(t, doc)
	root.Insert(0, "hi", Object{})
	root.SetAttribute("type", "p")

	if got := mustBytes(EncodeStateAsUpdate(doc, nil)); !bytes.Equal(got, wantV1) {
		t.Errorf("V1 update\n got %v\nwant %v", got, wantV1)
	}
	if got := mustBytes(EncodeStateAsUpdateV2(doc, nil)); !bytes.Equal(got, wantV2) {
		t.Errorf("V2 update\n got %v\nwant %v", got, wantV2)
	}

	// A position at the end of a root type is written by the root's name.
	// yjs: Y.encodeRelativePosition(Y.createRelativePositionFromTypeIndex(root, 2))
	wantPos := []byte{1, 7, 99, 111, 110, 116, 101, 110, 116, 0}
	if got := EncodeRelativePosition(NewRelativePositionFromTypeIndex(root, 2, 0)); !bytes.Equal(got, wantPos) {
		t.Errorf("relative position\n got %v\nwant %v", got, wantPos)
	}
}

// UndoManager captures a transaction when changedParentTypes holds a scope
// type, and reverts an item when isParentOf(scope, item) holds. A local edit
// put the embedded pointer in both places, which never equals the outer type
// the scope holds, so nothing was captured and Undo did nothing.
//
// yjs@13.6.31, captureTimeout 0: undoStack.length is 2; the first undo removes
// the attribute and keeps "hi", the second removes "hi".
func TestUndoManagerScopedOnXmlTextTracksLocalEdits(t *testing.T) {
	doc := NewDoc("guid", WithClientID(1))
	root := rootXMLText(t, doc)
	um := NewUndoManager(root, 0, nil)

	root.Insert(0, "hi", Object{})
	root.SetAttribute("type", "p")
	if got := len(um.UndoStack); got != 2 {
		t.Fatalf("undo stack has %d items, want 2", got)
	}

	um.Undo()
	if got, attr := root.ToString(), root.GetAttribute("type"); got != "hi" || attr != nil {
		t.Errorf("after one Undo, text = %q and type = %v, want %q and unset", got, attr, "hi")
	}
	um.Undo()
	if got := root.ToString(); got != "" {
		t.Errorf("after two Undos, text = %q, want empty", got)
	}
}

func TestUndoManagerScopedOnXmlElementTracksLocalEdits(t *testing.T) {
	doc := NewDoc("guid", WithClientID(1))
	el := NewYXmlElement("p")
	doc.GetXMLFragment("fragment").Insert(0, ArrayAny{el})
	um := NewUndoManager(el, 0, nil)

	el.Insert(0, ArrayAny{NewYXmlText()})
	um.Undo()

	if got := el.GetLength(); got != 0 {
		t.Errorf("after Undo, element has %d children, want 0", got)
	}
}

// The outer type is the one identity every path agrees on: the parent of a
// locally inserted item is the same value as the parent of the same item
// decoded on another replica.
func TestLocalAndDecodedItemsShareParentIdentity(t *testing.T) {
	check := func(side string, root *YXmlText) {
		t.Helper()
		if parent, ok := root.startItem().parent.(*YXmlText); !ok || parent != root {
			t.Errorf("%s text item parent = %T, want the root *YXmlText", side, root.startItem().parent)
		}
		if parent, ok := root.getMap()["type"].parent.(*YXmlText); !ok || parent != root {
			t.Errorf("%s attribute item parent = %T, want the root *YXmlText", side, root.getMap()["type"].parent)
		}
	}

	local := NewDoc("guid", WithClientID(1))
	root := rootXMLText(t, local)
	root.Insert(0, "hi", Object{})
	root.SetAttribute("type", "p")
	check("local", root)

	remote := NewDoc("guid", WithClientID(2))
	if err := ApplyUpdate(remote, mustBytes(EncodeStateAsUpdate(local, nil)), nil); err != nil {
		t.Fatal(err)
	}
	check("decoded", rootXMLText(t, remote))
}
