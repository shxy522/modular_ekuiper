#!/bin/bash
#
# Copyright 2021-2023 EMQ Technologies Co., Ltd.
#
# Licensed under the Apache License, Version 2.0 (the "License");
# you may not use this file except in compliance with the License.
# You may obtain a copy of the License at
#
#     http://www.apache.org/licenses/LICENSE-2.0
#
# Unless required by applicable law or agreed to in writing, software
# distributed under the License is distributed on an "AS IS" BASIS,
# WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
# See the License for the specific language governing permissions and
# limitations under the License.
#

set -euo pipefail

version=5.4.3
archive="apache-jmeter-$version.tgz"
sha512=e88802cc0dfcd6a2c8554911ae4574d7cfafcc8c6be6ade810b4677b7351831b0680d81cf2b0fb5bb4b9b3cf437528a044d7da74214a1bee351b273dbb53e439
cd "${RUNNER_TEMP:-/tmp}"
# Verify both download locations against the checksum published by Apache.
fetch_jmeter() {
    curl -fsSL --connect-timeout 10 --max-time "$2" "$1/jmeter/binaries/$archive" -o "$archive" &&
        echo "$sha512  $archive" | sha512sum -c -
}
fetch_jmeter https://repo.huaweicloud.com/apache 120 || fetch_jmeter https://archive.apache.org/dist 360
tar -xzf "$archive"
home="$PWD/apache-jmeter-$version"
echo "jmeter.save.saveservice.output_format=xml" >> "$home/bin/user.properties"
echo "jmeter.save.saveservice.response_data.on_error=true" >> "$home/bin/user.properties"
jar=mqtt-xmeter-1.13-jar-with-dependencies.jar
curl -fsSL --retry 3 "https://raw.githubusercontent.com/emqx/mqtt-jmeter/master/Download/v1.13.0/$jar" -o "$home/lib/ext/$jar"
sudo ln -s "$home" /opt/jmeter
