# Built by scripts/build-rpm.sh, which compiles the binary first and passes
# its location in _candy_stage. One static binary, front end embedded (NF-13).
%global debug_package %{nil}
%global __strip /bin/true

Name:           candy
Version:        %{_candy_version}
Release:        1%{?dist}
Summary:        CAN and CAN FD traffic simulator with a web interface
License:        MIT
URL:            https://github.com/selvedge/candy
ExclusiveArch:  x86_64
BuildRequires:  systemd-rpm-macros
Requires(pre):  shadow-utils
%{?systemd_requires}

%description
Candy transmits configurable CAN and CAN FD traffic onto real buses through
SocketCAN, so a Linux box can stand in for equipment that is not physically
present. Operators define equipment and scenarios and drive runs from a browser.

%prep
%build

%install
install -D -m 0755 %{_candy_stage}/candy          %{buildroot}%{_bindir}/candy
install -D -m 0644 %{_candy_stage}/candy.service  %{buildroot}%{_unitdir}/candy.service
install -D -m 0644 %{_candy_stage}/candy.conf     %{buildroot}%{_sysconfdir}/candy/candy.conf
install -D -m 0755 %{_candy_stage}/candy-purge    %{buildroot}%{_libexecdir}/candy/candy-purge
install -D -m 0644 %{_candy_stage}/openapi.yaml   %{buildroot}%{_docdir}/candy/openapi.yaml
install -D -m 0644 %{_candy_stage}/README.md      %{buildroot}%{_docdir}/candy/README.md
install -D -m 0644 %{_candy_stage}/LICENSE        %{buildroot}%{_licensedir}/candy/LICENSE
install -d -m 0750 %{buildroot}%{_sharedstatedir}/candy

%pre
# Dedicated system user (NF-14).
getent group candy >/dev/null || groupadd -r candy
getent passwd candy >/dev/null || \
    useradd -r -g candy -d %{_sharedstatedir}/candy -s /sbin/nologin -c "Candy CAN traffic simulator" candy
exit 0

%post
if [ $1 -eq 1 ]; then
    # First install: enable and start. Nothing transmits until an operator
    # starts a run.
    systemctl daemon-reload >/dev/null 2>&1 || :
    systemctl enable --now candy.service >/dev/null 2>&1 || :
fi

%preun
%systemd_preun candy.service

%postun
%systemd_postun_with_restart candy.service

%files
%{_bindir}/candy
%{_unitdir}/candy.service
%dir %{_sysconfdir}/candy
%config(noreplace) %{_sysconfdir}/candy/candy.conf
%dir %{_libexecdir}/candy
%{_libexecdir}/candy/candy-purge
%dir %{_docdir}/candy
%doc %{_docdir}/candy/openapi.yaml
%doc %{_docdir}/candy/README.md
%license %{_licensedir}/candy/LICENSE
# The data directory is owned, its contents are not: upgrade and removal leave
# equipment and scenario files in place (NF-15).
%dir %attr(0750,candy,candy) %{_sharedstatedir}/candy
