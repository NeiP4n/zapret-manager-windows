//go:build windows

package awg

import (
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

const warpACLInfo = windows.OWNER_SECURITY_INFORMATION | windows.GROUP_SECURITY_INFORMATION | windows.DACL_SECURITY_INFORMATION
const warpSystemSID = "S-1-5-18"
const warpAdminSID = "S-1-5-32-544"

type warpACE struct {
	kind, flags uint8
	mask        windows.ACCESS_MASK
	sid         string
}
type warpACLView struct {
	owner, group string
	entries      []warpACE
	protected    bool
}
type warpACLPolicy struct {
	sd       *windows.SECURITY_DESCRIPTOR
	expected warpACLView
}

// Compare access ACEs (type, effective flags, mask, SID, order) rather than
// string formatting or inheritance bookkeeping. The inherited flag itself
// does not grant access; the new descriptor is protected explicitly.
func viewWarpACL(sd *windows.SECURITY_DESCRIPTOR) (warpACLView, error) {
	if sd == nil || !sd.IsValid() {
		return warpACLView{}, fmt.Errorf("некорректный дескриптор WARP")
	}
	owner, _, err := sd.Owner()
	if err != nil || owner == nil || !owner.IsValid() {
		return warpACLView{}, fmt.Errorf("владелец WARP ACL не определён")
	}
	group, _, err := sd.Group()
	if err != nil || group == nil || !group.IsValid() {
		return warpACLView{}, fmt.Errorf("группа WARP ACL не определена")
	}
	acl, _, err := sd.DACL()
	if err != nil || acl == nil || acl.AceCount == 0 {
		return warpACLView{}, fmt.Errorf("DACL WARP отсутствует, NULL или пуст")
	}
	control, _, err := sd.Control()
	if err != nil {
		return warpACLView{}, err
	}
	v := warpACLView{owner: owner.String(), group: group.String(), protected: control&windows.SE_DACL_PROTECTED != 0}
	if v.owner == "" || v.group == "" {
		return warpACLView{}, fmt.Errorf("некорректный SID WARP")
	}
	for i := uint32(0); i < uint32(acl.AceCount); i++ {
		var a *windows.ACCESS_ALLOWED_ACE
		if err := windows.GetAce(acl, i, &a); err != nil {
			return warpACLView{}, err
		}
		if a == nil || a.Header.AceSize < uint16(unsafe.Offsetof(windows.ACCESS_ALLOWED_ACE{}.SidStart)+8) {
			return warpACLView{}, fmt.Errorf("некорректная запись DACL WARP")
		}
		if a.Header.AceType != windows.ACCESS_ALLOWED_ACE_TYPE && a.Header.AceType != windows.ACCESS_DENIED_ACE_TYPE {
			return warpACLView{}, fmt.Errorf("неподдерживаемая запись DACL WARP")
		}
		sid := (*windows.SID)(unsafe.Pointer(&a.SidStart))
		if !sid.IsValid() || uintptr(sid.Len())+unsafe.Offsetof(windows.ACCESS_ALLOWED_ACE{}.SidStart) > uintptr(a.Header.AceSize) {
			return warpACLView{}, fmt.Errorf("некорректный SID записи WARP")
		}
		id := sid.String()
		if id == "" {
			return warpACLView{}, fmt.Errorf("некорректный SID записи WARP")
		}
		v.entries = append(v.entries, warpACE{a.Header.AceType, a.Header.AceFlags &^ windows.INHERITED_ACE, a.Mask, id})
	}
	return v, nil
}

func effectiveWarpUser() (string, string, error) {
	tok := windows.GetCurrentProcessToken()
	u, err := tok.GetTokenUser()
	if err != nil {
		return "", "", err
	}
	g, err := tok.GetTokenPrimaryGroup()
	if err != nil {
		return "", "", err
	}
	if u.User.Sid == nil || g.PrimaryGroup == nil {
		return "", "", fmt.Errorf("не удалось определить SID процесса")
	}
	return u.User.Sid.String(), g.PrimaryGroup.String(), nil
}

// Existing ACLs can be frozen only when their allow entries are private.
// Unknown/broad trustees are rejected, rather than silently copied or
// expanded. Deny ACEs and the exact existing owner/group are preserved.
func checkPrivateWarpACL(v warpACLView, user string) error {
	if v.owner != user && v.owner != warpSystemSID && v.owner != warpAdminSID {
		// A foreign owner cannot be established as an authorized identity
		// from the file ACL alone. Reject instead of granting that identity
		// access to newly generated private keys.
		return fmt.Errorf("исходный владелец WARP не является текущим пользователем/SYSTEM/Administrators; безопасная замена не начата")
	}
	for _, a := range v.entries {
		if a.kind == windows.ACCESS_ALLOWED_ACE_TYPE && a.sid != user && a.sid != warpSystemSID && a.sid != warpAdminSID && a.sid != v.owner {
			return fmt.Errorf("исходный DACL WARP разрешает доступ другому субъекту; безопасная замена не начата")
		}
	}
	return nil
}

func captureWarpACL(path string, exists bool) (*warpACLPolicy, error) {
	user, group, err := effectiveWarpUser()
	if err != nil {
		return nil, fmt.Errorf("не удалось определить SID процесса WARP: %w", err)
	}
	if user == "" || group == "" {
		return nil, fmt.Errorf("пустой SID процесса WARP")
	}
	var sd *windows.SECURITY_DESCRIPTOR
	if exists {
		sd, err = windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, warpACLInfo)
	} else {
		// Explicit owner and protected allow list before any secret is written.
		sddl := "O:" + user + "G:" + group + "D:P(A;;FA;;;" + user + ")"
		if user != warpSystemSID {
			sddl += "(A;;FA;;;SY)"
		}
		sd, err = windows.SecurityDescriptorFromString(sddl)
	}
	if err != nil {
		return nil, fmt.Errorf("не удалось получить DACL WARP: %w", err)
	}
	original, err := viewWarpACL(sd)
	if err != nil {
		return nil, err
	}
	if err = checkPrivateWarpACL(original, user); err != nil {
		return nil, err
	}
	// Set DACL protection on a copy, removing auto-inherit requests. The
	// existing file itself is not changed. Its ACEs are carried into every
	// replacement and backup without any extra allow principals.
	absolute, err := sd.ToAbsolute()
	if err != nil {
		return nil, err
	}
	acl, _, err := absolute.DACL()
	if err != nil || acl == nil {
		return nil, fmt.Errorf("не удалось скопировать DACL WARP")
	}
	// Freeze inherited ACEs as explicit ACEs in this private in-memory copy.
	// This changes only inheritance metadata, not type, order, SID or mask.
	for i := uint32(0); i < uint32(acl.AceCount); i++ {
		var ace *windows.ACCESS_ALLOWED_ACE
		if err = windows.GetAce(acl, i, &ace); err != nil || ace == nil {
			return nil, fmt.Errorf("не удалось скопировать ACE WARP")
		}
		ace.Header.AceFlags &^= windows.INHERITED_ACE
	}
	if err = absolute.SetControl(windows.SE_DACL_PROTECTED|windows.SE_DACL_AUTO_INHERIT_REQ, windows.SE_DACL_PROTECTED); err != nil {
		return nil, err
	}
	protected, err := absolute.ToSelfRelative()
	if err != nil {
		return nil, err
	}
	expected, err := viewWarpACL(protected)
	if err != nil {
		return nil, err
	}
	if !expected.protected || original.owner != expected.owner || original.group != expected.group || !reflect.DeepEqual(original.entries, expected.entries) {
		return nil, fmt.Errorf("исходный DACL WARP не удалось защитить без изменений")
	}
	return &warpACLPolicy{sd: protected, expected: expected}, nil
}

func (p *warpACLPolicy) verifyDescriptor(sd *windows.SECURITY_DESCRIPTOR, protected bool) error {
	got, err := viewWarpACL(sd)
	if err != nil {
		return err
	}
	if (protected && !got.protected) || got.owner != p.expected.owner || got.group != p.expected.group || !reflect.DeepEqual(got.entries, p.expected.entries) {
		return fmt.Errorf("права WARP не совпадают с защищённым исходным DACL")
	}
	return nil
}
func (p *warpACLPolicy) verify(path string, protected bool) error {
	sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, warpACLInfo)
	if err != nil {
		return fmt.Errorf("не удалось проверить DACL WARP: %w", err)
	}
	return p.verifyDescriptor(sd, protected)
}

func (p *warpACLPolicy) create(dir, pattern string) (*os.File, error) {
	if p == nil || p.sd == nil {
		return nil, fmt.Errorf("отсутствует политика DACL WARP")
	}
	for i := 0; i < 16; i++ {
		path := filepath.Join(dir, strings.Replace(pattern, "*", rand.Text(), 1))
		name, err := windows.UTF16PtrFromString(path)
		if err != nil {
			return nil, err
		}
		sa := windows.SecurityAttributes{Length: uint32(unsafe.Sizeof(windows.SecurityAttributes{})), SecurityDescriptor: p.sd}
		// CREATE_NEW is atomic. No CreateTemp/chmod interval: the descriptor
		// is supplied at creation, then verified on the same handle before
		// the first byte of configuration can reach the filesystem.
		h, err := windows.CreateFile(name, windows.GENERIC_WRITE|windows.READ_CONTROL|windows.FILE_READ_ATTRIBUTES, 0, &sa, windows.CREATE_NEW, windows.FILE_ATTRIBUTE_NORMAL, 0)
		runtime.KeepAlive(p)
		if errors.Is(err, windows.ERROR_FILE_EXISTS) || errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
			continue
		}
		if err != nil {
			return nil, fmt.Errorf("не удалось создать WARP с закрытым DACL: %w", err)
		}
		sd, err := windows.GetSecurityInfo(h, windows.SE_FILE_OBJECT, warpACLInfo)
		if err == nil {
			err = p.verifyDescriptor(sd, true)
		}
		if err != nil {
			_ = windows.CloseHandle(h)
			_ = os.Remove(path)
			return nil, fmt.Errorf("DACL пустого файла WARP не подтверждён: %w", err)
		}
		f := os.NewFile(uintptr(h), path)
		if f == nil {
			_ = windows.CloseHandle(h)
			_ = os.Remove(path)
			return nil, fmt.Errorf("дескриптор файла WARP недоступен")
		}
		return f, nil
	}
	return nil, fmt.Errorf("не удалось создать уникальный закрытый файл WARP")
}
