//go:build windows

package service

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

func readNICCounters() (rx, tx uint64, err error) {
	var table *windows.MibIfTable2
	if err := windows.GetIfTable2Ex(windows.MibIfTableNormal, &table); err != nil {
		return 0, 0, err
	}
	defer windows.FreeMibTable(unsafe.Pointer(table))
	if table == nil || table.NumEntries == 0 {
		return 0, 0, nil
	}
	rows := unsafe.Slice(&table.Table[0], table.NumEntries)
	for i := range rows {
		row := rows[i]
		if row.Type == windows.IF_TYPE_SOFTWARE_LOOPBACK {
			continue
		}
		rx += row.InOctets
		tx += row.OutOctets
	}
	return rx, tx, nil
}
