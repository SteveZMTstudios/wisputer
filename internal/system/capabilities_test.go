package system

import "testing"

func TestParseMountedVolumes(t *testing.T) {
	mounts := `sysfs /sys sysfs rw,nosuid,nodev,noexec,relatime 0 0
/dev/mmcblk0p2 / ext4 rw,noatime 0 0
/dev/sda1 /media/steve/USB\040Drive vfat rw,nosuid,nodev,relatime 0 0
/dev/sdb1 /mnt/backup ext4 ro,relatime 0 0
tmpfs /mnt/ignored tmpfs rw,nosuid 0 0
/dev/sdc1 /run/media/steve/SDCARD exfat rw,nosuid 0 0
`
	vols := ParseMountedVolumes(mounts)
	if len(vols) != 3 {
		t.Fatalf("got %d volumes (%+v), want 3", len(vols), vols)
	}
	if vols[0].Mount != "/media/steve/USB Drive" || vols[0].Label != "USB Drive" || !vols[0].Writable {
		t.Errorf("unexpected vol[0]: %+v", vols[0])
	}
	if vols[1].Mount != "/mnt/backup" || vols[1].Writable {
		t.Errorf("unexpected vol[1]: %+v", vols[1])
	}
	if vols[2].Mount != "/run/media/steve/SDCARD" || vols[2].FSType != "exfat" {
		t.Errorf("unexpected vol[2]: %+v", vols[2])
	}
	if vols[0].Source != "/dev/sda1" {
		t.Errorf("unexpected source: %+v", vols[0])
	}
}

func TestParseUnmountedVolumes(t *testing.T) {
	out := `{
	  "blockdevices": [
	    {"name":"sda","path":"/dev/sda","type":"disk","fstype":null,"label":null,"size":256000000000,"mountpoint":null,"tran":"usb","model":"CHIPFANCIER SE","rm":false,"hotplug":false,"parttype":null,
	     "children":[
	       {"name":"sda1","path":"/dev/sda1","type":"part","fstype":"ntfs","label":null,"size":255000000000,"mountpoint":null,"tran":null,"model":null,"rm":false,"hotplug":false,"parttype":"ebd0a0a2-b9e5-4433-87c0-68b6b72699c7"},
	       {"name":"sda2","path":"/dev/sda2","type":"part","fstype":"vfat","label":"VTOYEFI","size":33554432,"mountpoint":null,"tran":null,"model":null,"rm":false,"hotplug":false,"parttype":"ebd0a0a2-b9e5-4433-87c0-68b6b72699c7"},
	       {"name":"sda3","path":"/dev/sda3","type":"part","fstype":"exfat","label":"BACKUP","size":1000000,"mountpoint":"/run/media/steve/BACKUP","tran":null,"model":null,"rm":false,"hotplug":false,"parttype":"ebd0a0a2-b9e5-4433-87c0-68b6b72699c7"}
	     ]},
	    {"name":"mmcblk0","path":"/dev/mmcblk0","type":"disk","fstype":null,"label":null,"size":64,"mountpoint":null,"tran":"mmc","model":null,"rm":false,"hotplug":true,"parttype":null,
	     "children":[
	       {"name":"mmcblk0p1","path":"/dev/mmcblk0p1","type":"part","fstype":"vfat","label":"BOOT","size":64,"mountpoint":"/boot/firmware","tran":"mmc","model":null,"rm":false,"hotplug":false,"parttype":null}
	     ]},
	    {"name":"sdb","path":"/dev/sdb","type":"disk","fstype":null,"label":null,"size":64,"mountpoint":null,"tran":null,"model":"USB Stick","rm":true,"hotplug":true,"parttype":null,
	     "children":[
	       {"name":"sdb1","path":"/dev/sdb1","type":"part","fstype":"vfat","label":"STICK","size":64,"mountpoint":null,"tran":null,"model":null,"rm":false,"hotplug":false,"parttype":null}
	     ]}
	  ]
	}`
	vols := ParseUnmountedVolumes([]byte(out))
	if len(vols) != 2 {
		t.Fatalf("got %d volumes (%+v), want 2", len(vols), vols)
	}
	// Sorted by name: sda1 then sdb1.
	if vols[0].Name != "sda1" || vols[0].Label != "CHIPFANCIER SE" || vols[0].FSType != "ntfs" || vols[0].Path != "/dev/sda1" {
		t.Errorf("unexpected vol[0]: %+v", vols[0])
	}
	if vols[1].Name != "sdb1" || vols[1].Label != "STICK" || vols[1].Path != "/dev/sdb1" {
		t.Errorf("unexpected vol[1]: %+v", vols[1])
	}
	if got := ParseUnmountedVolumes([]byte("not json")); len(got) != 0 {
		t.Errorf("invalid JSON returned volumes: %+v", got)
	}
}

func TestParseSSListening(t *testing.T) {
	out := `tcp LISTEN 0 128 0.0.0.0:22 0.0.0.0:* users:(("sshd",pid=512,fd=3))
tcp LISTEN 0 4096 [::]:443 [::]:* users:(("wisputer",pid=900,fd=7))
udp UNCONN 0 0 127.0.0.1:5353 0.0.0.0:* users:(("avahi-daemon",pid=400,fd=12))
tcp ESTAB 0 0 10.0.0.2:443 10.0.0.3:54321
`
	ports := ParseSSListening(out)
	if len(ports) != 3 {
		t.Fatalf("got %d ports (%+v), want 3", len(ports), ports)
	}
	if ports[0].Port != 22 || ports[0].Process != "sshd" || ports[0].Proto != "tcp" {
		t.Errorf("unexpected port[0]: %+v", ports[0])
	}
	if ports[1].Port != 443 || ports[1].Address != "::" || ports[1].Process != "wisputer" {
		t.Errorf("unexpected port[1]: %+v", ports[1])
	}
	if ports[2].Port != 5353 || ports[2].Proto != "udp" {
		t.Errorf("unexpected port[2]: %+v", ports[2])
	}
}

func TestParseProcNetListening(t *testing.T) {
	content := `  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode
   0: 00000000:0016 00000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 12345 1 0 100 0 0 10 0
   1: 0100007F:1F90 00000000:0000 0A 00000000:00000000 00:00000000 00000000  1000        0 12346 1 0 100 0 0 10 0
   2: 0200000A:01BB 0300000A:9999 01 00000000:00000000 00:00000000 00000000  1000        0 12347 1 0 100 0 0 10 0
`
	ports := ParseProcNetListening(content, "tcp", "0A")
	if len(ports) != 2 {
		t.Fatalf("got %d ports (%+v), want 2", len(ports), ports)
	}
	if ports[0].Address != "0.0.0.0" || ports[0].Port != 22 {
		t.Errorf("unexpected port[0]: %+v", ports[0])
	}
	if ports[1].Address != "127.0.0.1" || ports[1].Port != 8080 {
		t.Errorf("unexpected port[1]: %+v", ports[1])
	}
}
